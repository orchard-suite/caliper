package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// tries is how many times one request is sent before it fails.
	tries = 4
	// firstWait is how long it waits before the second try. Each wait after is
	// twice the last, unless the hub says how long to wait.
	firstWait = time.Second
	// tryLimit is how long one try may take, and sendLimit all of a push.
	tryLimit  = 30 * time.Second
	sendLimit = 5 * time.Minute
	// answerLimit is the most bytes of an answer it reads.
	answerLimit = 4 << 20
	// refusalsShown is how many refusals one error names.
	refusalsShown = 5
)

// Client talks to one hub.
type Client struct {
	address, token string
	http           *http.Client
	wait           func(ctx context.Context, d time.Duration) error
}

// New answers a client of the hub at an address, which is the one its
// machines push to, with the token of a source there.
func New(address, token string) (*Client, error) {
	at, err := url.Parse(strings.TrimSpace(address))
	// The address is not repeated: one with a sign-in in it is a secret.
	if err != nil || at.Scheme != "http" && at.Scheme != "https" || at.Host == "" || at.User != nil || at.RawQuery != "" {
		return nil, errors.New("the hub's address is no plain URL, such as https://orrery-ingest.example.com")
	}
	return &Client{
		address: strings.TrimRight(at.String(), "/"),
		token:   strings.TrimSpace(token),
		http: &http.Client{
			Timeout: tryLimit,
			// A hub's machine address redirects nothing. What does is a sign-in
			// page, which would take the push and answer as if all went well.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		wait: wait,
	}, nil
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Sent is what the hub did with the laws of a push.
type Sent struct {
	Created, Updated, Unchanged int
	// Missing is how many the hub had that the push did not hold.
	Missing int
}

// answer is every part of the hub's answers the client reads.
type answer struct {
	ID       string    `json:"id"`
	Counts   Sent      `json:"counts"`
	Error    string    `json:"error"`
	Errors   []refusal `json:"errors"`
	Rejected []refusal `json:"rejected"`
}

// refusal is one thing the hub did not take.
type refusal struct {
	Blueprint string `json:"blueprint"`
	Key       string `json:"key"`
	Field     string `json:"field"`
	Reason    string `json:"reason"`
}

func (r refusal) String() string {
	at := r.Blueprint
	if r.Key != "" {
		at += " " + r.Key
	}
	if r.Field != "" {
		at += ", field " + r.Field
	}
	return strings.TrimPrefix(at+": "+r.Reason, ": ")
}

// Send sends the requests of a push, in order. It stops at the first one the
// hub refuses, in part or in full, and then tells the hub the run failed, so
// no law it did not get to is taken as gone.
func (c *Client) Send(ctx context.Context, requests []Request) (Sent, error) {
	ctx, stop := context.WithTimeout(ctx, sendLimit)
	defer stop()
	var run string
	var last answer
	for _, r := range requests {
		got, err := c.ask(ctx, r.in(run))
		if err == nil && run == "" && strings.HasSuffix(r.Path, "/runs") {
			if run = got.ID; run == "" {
				err = errors.New("the hub opened a run and gave it no id")
			}
		}
		if err != nil {
			err = c.clean(err)
			if run != "" {
				c.giveUp(ctx, run, err)
			}
			return Sent{}, err
		}
		last = got
	}
	return last.Counts, nil
}

// giveUp tells the hub a run failed. The push has its error already, so this
// adds none: a run nobody ends is let go of by the hub.
func (c *Client) giveUp(ctx context.Context, run string, why error) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), tryLimit)
	defer stop()
	r := Request{Method: http.MethodPost, Path: "/v1/ingest/runs/" + runSlot + "/fail", Body: map[string]string{"reason": why.Error()}}
	_, _, _ = c.once(ctx, r.in(run))
}

// clean keeps the token out of an error, whoever wrote it.
func (c *Client) clean(err error) error {
	if text := err.Error(); c.token != "" && strings.Contains(text, c.token) {
		return errors.New(strings.ReplaceAll(text, c.token, "[the token]"))
	}
	return err
}

// unasked says an answer gave no time to wait.
const unasked time.Duration = -1

// ask sends one request, and again where another try may go better. Each
// request may be sent twice: the hub writes the same thing once, and a run
// opened twice leaves the first behind.
func (c *Client) ask(ctx context.Context, r Request) (answer, error) {
	pause := firstWait
	for try := 1; ; try++ {
		got, after, err := c.once(ctx, r)
		var again errAgain
		if err == nil || !errors.As(err, &again) {
			return got, err
		}
		if ctx.Err() != nil || try == tries {
			return answer{}, fmt.Errorf("%w (tried %d times)", err, try)
		}
		if after == unasked {
			after = pause
		}
		if end, held := ctx.Deadline(); held && time.Until(end) < after {
			return answer{}, fmt.Errorf("%w; it asks to wait %s, which is longer than a push may take", err, after)
		}
		if stopped := c.wait(ctx, after); stopped != nil {
			return answer{}, fmt.Errorf("%w; %w", err, stopped)
		}
		pause *= 2
	}
}

// errAgain is an error another try may not meet.
type errAgain struct{ error }

func (e errAgain) Unwrap() error { return e.error }

// once sends one request. With an error it answers how long the hub asks to
// wait, or unasked.
func (c *Client) once(ctx context.Context, r Request) (answer, time.Duration, error) {
	var body io.Reader
	if r.Body != nil {
		text, err := json.Marshal(r.Body)
		if err != nil {
			return answer{}, unasked, err
		}
		body = bytes.NewReader(text)
	}
	call, err := http.NewRequestWithContext(ctx, r.Method, c.address+r.Path, body)
	if err != nil {
		return answer{}, unasked, err
	}
	call.Header.Set("Authorization", "Bearer "+c.token)
	call.Header.Set("Content-Type", "application/json")
	call.Header.Set("User-Agent", "caliper")
	response, err := c.http.Do(call)
	if err != nil {
		return answer{}, unasked, errAgain{fmt.Errorf("the hub did not answer: %w", err)}
	}
	defer response.Body.Close()
	text, err := io.ReadAll(io.LimitReader(response.Body, answerLimit))
	if err != nil {
		return answer{}, unasked, errAgain{fmt.Errorf("the hub's answer was cut off: %w", err)}
	}
	var got answer
	unread := json.Unmarshal(text, &got)
	status := response.StatusCode
	switch {
	case status == http.StatusTooManyRequests || status >= 500:
		return answer{}, waitOf(response.Header.Get("Retry-After")), errAgain{refused(r, response.Status, got)}
	case status >= 300 && status < 400:
		return answer{}, unasked, fmt.Errorf("the hub sends %s elsewhere (%s), so this is not the address its machines push to", r.about, response.Status)
	case status >= 400 || status == http.StatusMultiStatus || len(got.Rejected) > 0:
		return answer{}, unasked, refused(r, response.Status, got)
	case unread != nil:
		return answer{}, unasked, fmt.Errorf("what answered %s with %s is no hub: %w", r.about, response.Status, unread)
	}
	return got, unasked, nil
}

// refused names what the hub did not take, in its own words.
func refused(r Request, status string, got answer) error {
	text := fmt.Sprintf("the hub refused %s (%s)", r.about, status)
	all := append(got.Rejected, got.Errors...)
	if got.Error != "" && (len(all) == 0 || got.Error != "rejected") {
		text += ": " + got.Error
	}
	for _, one := range all[:min(refusalsShown, len(all))] {
		text += "\n  " + one.String()
	}
	if more := len(all) - refusalsShown; more > 0 {
		text += fmt.Sprintf("\n  and %d more", more)
	}
	return errors.New(text)
}

// waitOf reads how long a hub asks to wait: in seconds, or until a time.
func waitOf(text string) time.Duration {
	if seconds, err := strconv.Atoi(text); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if until, err := http.ParseTime(text); err == nil {
		return max(0, time.Until(until))
	}
	return unasked
}
