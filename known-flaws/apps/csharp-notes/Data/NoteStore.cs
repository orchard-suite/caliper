using Microsoft.Data.SqlClient;

namespace Notes.Data
{
    public record Note(long Id, string Title, string Body);

    public class NoteStore
    {
        private readonly string _connection;

        public NoteStore(string connection)
        {
            _connection = connection;
        }

        // A person's own notes whose title holds some words.
        public async Task<List<Note>> Of(string owner, string words)
        {
            using var conn = new SqlConnection(_connection);
            await conn.OpenAsync();
            using var cmd = new SqlCommand(
                "select top 100 Id, Title, Body from Notes where Owner = @owner and charindex(@words, Title) > 0 order by Id", conn);
            cmd.Parameters.AddWithValue("@owner", owner);
            cmd.Parameters.AddWithValue("@words", words);
            using var reader = await cmd.ExecuteReaderAsync();
            var notes = new List<Note>();
            while (await reader.ReadAsync())
            {
                notes.Add(new Note(reader.GetInt64(0), reader.GetString(1), reader.GetString(2)));
            }
            return notes;
        }

        // Takes a note away, and answers false when the person has no such note.
        public async Task<bool> Remove(string owner, long id)
        {
            using var conn = new SqlConnection(_connection);
            await conn.OpenAsync();
            using var cmd = new SqlCommand("delete from Notes where Owner = @owner and Id = @id", conn);
            cmd.Parameters.AddWithValue("@owner", owner);
            cmd.Parameters.AddWithValue("@id", id);
            return await cmd.ExecuteNonQueryAsync() > 0;
        }
    }
}
