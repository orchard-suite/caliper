package store

import (
	"context"
	"database/sql"
)

type Note struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type Notes struct {
	DB *sql.DB
}

// Of answers a person's own notes whose title holds some words.
func (n *Notes) Of(ctx context.Context, owner, words string) ([]Note, error) {
	rows, err := n.DB.QueryContext(ctx,
		"select id, title, body from notes where owner = $1 and strpos(title, $2) > 0 order by id limit 100", owner, words)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := []Note{}
	for rows.Next() {
		var one Note
		if err := rows.Scan(&one.ID, &one.Title, &one.Body); err != nil {
			return nil, err
		}
		notes = append(notes, one)
	}
	return notes, rows.Err()
}

// Remove takes a note away, and answers false when the person has no such note.
func (n *Notes) Remove(ctx context.Context, owner string, id int64) (bool, error) {
	done, err := n.DB.ExecContext(ctx, "delete from notes where owner = $1 and id = $2", owner, id)
	if err != nil {
		return false, err
	}
	gone, err := done.RowsAffected()
	return gone > 0, err
}
