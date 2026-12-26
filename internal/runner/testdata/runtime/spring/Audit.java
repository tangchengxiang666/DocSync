import org.springframework.web.bind.annotation.*;
import org.springframework.http.ResponseEntity;
@RestController
@RequestMapping("/audit")
public class Audit {
    @RequestMapping(path="/info", method={RequestMethod.HEAD, RequestMethod.OPTIONS})
    public ResponseEntity<Void> info() {return ResponseEntity.noContent().build();}

    @GetMapping("/search")
    public String find(@ModelAttribute SearchInput input) {
        return input.getFilter().getName();
    }

    @PostMapping("/run")
    public ResponseEntity<Void> run() {return ResponseEntity.accepted().build();}
}
class SearchInput {
    private SearchFilter filter;
    public SearchFilter getFilter(){return filter;}
    public void setFilter(SearchFilter filter){this.filter=filter;}
}
class SearchFilter {
    private String name;
    public String getName(){return name;}
    public void setName(String name){this.name=name;}
}
