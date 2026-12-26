import java.util.Optional;
import java.util.List;
import org.springframework.web.bind.annotation.*;
import org.springframework.web.multipart.MultipartFile;
@RestController
public class Trial {
 @GetMapping("/g")
 public String simple(String name,int page,boolean enabled,Color color,String[] tags,Optional<String> opt){return name+":"+page+":"+enabled+":"+color+":"+String.join(",",tags)+":"+opt.orElse("-");}
 @GetMapping("/list")
 public String list(List<String> names){return names.toString();}
 @PostMapping("/simple")
 public String postSimple(String title){return title;}
 @DeleteMapping("/del-obj")
 public String del(CreateReq req){return req.getName()+":"+req.getAge();}
 @DeleteMapping("/del-ma")
 public String explicit(@ModelAttribute CreateReq req){return req.getName()+":"+req.getAge();}
 @PostMapping("/upload-opt")
 public String upload(Optional<MultipartFile> file,@RequestParam("title") String title){return title+":"+file.isPresent();}
 @GetMapping("/cars/{id}")
 public String matrix(@PathVariable int id,@MatrixVariable(value="sz",required=false) String sz){return id+":"+sz;}
 @PostMapping("/new")
 public org.springframework.http.ResponseEntity<String> add(){return new org.springframework.http.ResponseEntity<>("ok",org.springframework.http.HttpStatus.CREATED);}
}
enum Color {Red,Blue}
class CreateReq {
 private String name; private Integer age;
 public String getName(){return name;}
 public void setName(String value){name=value;}
 public Integer getAge(){return age;}
 public void setAge(Integer value){age=value;}
}
