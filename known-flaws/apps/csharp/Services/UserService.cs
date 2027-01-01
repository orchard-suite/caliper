using App.Data;

namespace App.Services
{
    public class UserQuery
    {
        public string Name { get; set; }
    }

    public class UserService
    {
        private readonly UserRepository _repo;

        public UserService(UserRepository repo)
        {
            _repo = repo;
        }

        public object FindLookup(string name)
        {
            return _repo.QueryLookup(name);
        }

        public object FindFilter(UserQuery q)
        {
            return _repo.QueryFilter(q.Name);
        }

        public object FindAdmins()
        {
            return _repo.QueryAdmins("admin");
        }

        public object FindAudit(string note)
        {
            return _repo.QueryAudit(note, "admin");
        }

        public object FindExact(string name)
        {
            return _repo.QueryExact(name);
        }
    }
}
