package springboot

import "testing"

func TestEntityReturns(t *testing.T) {
	for body, want := range map[string]string{
		`new org.springframework.http.ResponseEntity<>("ok",org.springframework.http.HttpStatus.CREATED)`: "201",
		`ResponseEntity.status(HttpStatus.CREATED).body("ok")`:                                            "201",
		`ResponseEntity.noContent().build()`:                                                              "204",
		`ResponseEntity.accepted().build()`:                                                               "202",
		`ResponseEntity.status(201).build()`:                                                              "201",
	} {
		src := "class C {public ResponseEntity<String> add(){return " + body + ";}}"
		td, _, err := ParseFile(src, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := td.Methods[0].ResponseCodes; len(got) != 1 || got[0] != want {
			t.Errorf("%s: want %s got %v", body, want, got)
		}
	}
}
