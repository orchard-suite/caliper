using System.Data.SqlClient;

namespace App.Data
{
    public interface IUserRepository
    {
        object QueryMatch(string name);
    }

    public static class StaticStore
    {
        public static object Find(string name)
        {
            var conn = new SqlConnection("x");
            var cmd = new SqlCommand("select * from users where name = '" + name + "'", conn);
            return cmd.ExecuteReader();
        }
    }

    public class UserRepository : IUserRepository
    {
        private readonly SqlConnection _conn = new SqlConnection("x");

        public object QueryLookup(string name)
        {
            var cmd = new SqlCommand("select * from users where name = '" + name + "'", _conn);
            return cmd.ExecuteReader();
        }

        public object QueryMatch(string name)
        {
            var cmd = new SqlCommand("select * from users where name = '" + name + "'", _conn);
            return cmd.ExecuteReader();
        }

        public object QueryFilter(string name)
        {
            var cmd = new SqlCommand("select * from users where name = '" + name + "'", _conn);
            return cmd.ExecuteReader();
        }

        public object QueryAdmins(string name)
        {
            var cmd = new SqlCommand("select * from users where name = '" + name + "'", _conn);
            return cmd.ExecuteReader();
        }

        public object QueryAudit(string note, string name)
        {
            System.Console.WriteLine(note);
            var cmd = new SqlCommand("select * from users where name = '" + name + "'", _conn);
            return cmd.ExecuteReader();
        }

        public object QueryExact(string name)
        {
            var cmd = new SqlCommand("select * from users where name = @name", _conn);
            cmd.Parameters.AddWithValue("@name", name);
            return cmd.ExecuteReader();
        }
    }
}
