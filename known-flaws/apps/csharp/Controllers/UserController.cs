using Microsoft.AspNetCore.Mvc;
using App.Services;
using App.Data;

namespace App.Controllers
{
    [ApiController]
    public class UserController : ControllerBase
    {
        private readonly UserService _svc;
        private readonly IUserRepository _repo;

        public UserController(UserService svc, IUserRepository repo)
        {
            _svc = svc;
            _repo = repo;
        }

        [HttpGet("search")]
        public IActionResult Search([FromQuery] string name)
        {
            return Ok(StaticStore.Find(name));
        }

        [HttpGet("lookup")]
        public IActionResult Lookup([FromQuery] string name)
        {
            return Ok(_svc.FindLookup(name));
        }

        [HttpGet("match")]
        public IActionResult Match([FromQuery] string name)
        {
            return Ok(_repo.QueryMatch(name));
        }

        [HttpGet("filter")]
        public IActionResult Filter([FromQuery] string name)
        {
            var q = new UserQuery { Name = name };
            return Ok(_svc.FindFilter(q));
        }

        [HttpGet("admins")]
        public IActionResult Admins([FromQuery] string name)
        {
            return Ok(_svc.FindAdmins());
        }

        [HttpGet("audit")]
        public IActionResult Audit([FromQuery] string name)
        {
            return Ok(_svc.FindAudit(name));
        }

        [HttpGet("exact")]
        public IActionResult Exact([FromQuery] string name)
        {
            return Ok(_svc.FindExact(name));
        }
    }
}
