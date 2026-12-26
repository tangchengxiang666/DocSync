using System;
using System.Collections.Generic;
using Microsoft.AspNetCore.Mvc;
public enum Color { Red, Blue }
public class Palette {
 public Color Paint {get;set;}
 public Color? Other {get;set;}
}
[ApiController]
[Route("api/[controller]")]
public class NController : ControllerBase {
 [HttpGet("arr")]
 public string ArrayInput(string[] tags) => string.Join(",",tags);
 [HttpGet("list")]
 public string ListInput(List<int> ids) => string.Join(",",ids);
 [HttpGet("expl")]
 public string Explicit([FromQuery] string[] tags) => string.Join(",",tags);
 [HttpGet("enum")]
 public string Named([FromQuery] Color color, [FromQuery] Color? opt) => color.ToString();
 [HttpGet("route/{color}")]
 public string RouteColor([FromRoute] Color color) => color.ToString();
 [HttpGet("guid")]
 public string Inferred(Guid id,DateTime day,bool flag,double ratio,Color color) => color.ToString();
 [HttpPost("body")]
 public Palette Body([FromBody] Palette p) => p;
 [HttpPost("created")]
 public IActionResult NewItem() => Created("/resource",new {});
 [HttpPost("accepted")]
 public IActionResult Accept() => Accepted();
 [HttpDelete("removed")]
 public IActionResult Remove() => NoContent();
}
