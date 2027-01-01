import { Pool } from "pg";

export interface Note {
  id: number;
  title: string;
  body: string;
}

export class NoteStore {
  constructor(private readonly pool: Pool) {}

  // A person's own notes whose title holds some words.
  async of(owner: string, words: string): Promise<Note[]> {
    const found = await this.pool.query<Note>(
      "select id, title, body from notes where owner = $1 and strpos(title, $2) > 0 order by id limit 100",
      [owner, words],
    );
    return found.rows;
  }

  // Takes a note away, and answers false when the person has no such note.
  async remove(owner: string, id: number): Promise<boolean> {
    const done = await this.pool.query("delete from notes where owner = $1 and id = $2", [owner, id]);
    return (done.rowCount ?? 0) > 0;
  }
}

// Answers whose token this is. Only each token's hash is kept.
export async function ownerOf(pool: Pool, tokenHash: Buffer): Promise<string | undefined> {
  const found = await pool.query<{ owner: string }>(
    "select owner from sessions where token_hash = $1 and ends_at > now()",
    [tokenHash],
  );
  return found.rows[0]?.owner;
}
