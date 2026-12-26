using Microsoft.AspNetCore.Mvc;
[ApiController]
[Route("api/[controller]")]
public class ItemsController : ControllerBase {
    /*
    [HttpGet("obsolete")]
    public IActionResult Gone() => Ok();
    */
    [HttpGet]
    [Route("detail/{id:int}")]
    public IActionResult Detail(int id) => Ok(id);

    [Route("change")]
    [HttpPost]
    public IActionResult Change() => Accepted();

    [HttpGet("other")]
    public IActionResult Other() => Ok();

    [HttpHead("info")]
    public IActionResult Info() => NoContent();

    [HttpOptions("info")]
    public IActionResult Options() => NoContent();
}
