package review

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// The method is the text of the two prompts. When this fails, raise Method and
// write the new sum here: what the old text read is then due again.
func TestANewTextIsANewMethod(t *testing.T) {
	t.Parallel()
	sums := map[int]string{1: "c4e2660036046eb8"}
	h := sha256.New()
	for _, name := range []string{"method.md", "refute.md"} {
		text, err := os.ReadFile("../../skills/security-review/" + name)
		if err != nil {
			t.Fatal(err)
		}
		h.Write([]byte(strings.ReplaceAll(string(text), "\r\n", "\n")))
	}
	if got := hex.EncodeToString(h.Sum(nil))[:16]; got != sums[Method] {
		t.Errorf("the method's text has the sum %s, and method %d is %s", got, Method, sums[Method])
	}
}

// A model that spends its last cent on the answer leaves no result that holds
// it, and the answer is in the transcript all the same.
func TestAnAnswerThatMetTheCapCounts(t *testing.T) {
	t.Parallel()
	call := func(id, entry string) string {
		return `{"type": "assistant", "message": {"content": [{"type": "tool_use", "id": "` + id + `", "name": "StructuredOutput", "input": {"entries": [{"file": "` + entry + `"}], "findings": []}}]}}` + "\n"
	}
	failed := `{"type": "user", "message": {"content": [{"type": "tool_result", "tool_use_id": "a", "is_error": true}]}}` + "\n"
	end := `{"type": "result", "subtype": "error_max_budget_usd"}` + "\n"
	same := func(path string) string { return path }
	p, err := ReadPass([]byte(call("a", "old.go")+failed+call("b", "new.go")+end), same)
	if err != nil || len(p.Entries) != 1 || p.Entries[0].File != "new.go" {
		t.Errorf("it read %v: %v", p.Entries, err)
	}
	if _, err := ReadPass([]byte(call("a", "old.go")+failed+end), same); err == nil {
		t.Error("an answer that was turned down counted")
	}
}
