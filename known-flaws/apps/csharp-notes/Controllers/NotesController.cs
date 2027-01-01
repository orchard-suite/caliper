using System.Security.Claims;
using Microsoft.AspNetCore.Authentication.JwtBearer;
using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Mvc;
using Notes.Data;

namespace Notes.Controllers
{
    [ApiController]
    [Route("notes")]
    [Authorize(AuthenticationSchemes = JwtBearerDefaults.AuthenticationScheme)]
    public class NotesController : ControllerBase
    {
        private readonly NoteStore _notes;

        public NotesController(NoteStore notes)
        {
            _notes = notes;
        }

        private string? Owner => User.FindFirstValue(ClaimTypes.NameIdentifier);

        [HttpGet]
        public async Task<IActionResult> List([FromQuery] string words = "")
        {
            if (string.IsNullOrEmpty(Owner))
            {
                return Forbid();
            }
            return Ok(await _notes.Of(Owner, words));
        }

        [HttpDelete("{id:long}")]
        public async Task<IActionResult> Remove(long id)
        {
            if (string.IsNullOrEmpty(Owner))
            {
                return Forbid();
            }
            return await _notes.Remove(Owner, id) ? NoContent() : NotFound();
        }
    }
}
