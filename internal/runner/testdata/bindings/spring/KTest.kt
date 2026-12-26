@RestController
class OtherController {
    @GetMapping("/kt")
    fun getByName(name: String, page: Int): String = name
}
