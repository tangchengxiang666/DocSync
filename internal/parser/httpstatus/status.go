// Package httpstatus resolves literal and framework enum response codes.
package httpstatus

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

var codes = func() map[string]string {
	result := map[string]string{"I_AM_A_TEAPOT": "418", "UNPROCESSABLE_CONTENT": "422", "CONTENT_TOO_LARGE": "413", "MOVED_TEMPORARILY": "302"}
	for n := 100; n < 600; n++ {
		if text := http.StatusText(n); text != "" {
			name := strings.NewReplacer(" ", "_", "-", "_", "'", "").Replace(strings.ToUpper(text))
			result[name] = strconv.Itoa(n)
		}
	}
	return result
}()

func Resolve(value string) string {
	value = strings.TrimSpace(value)
	if n, err := strconv.Atoi(value); err == nil && n >= 100 && n <= 599 && len(value) == 3 {
		return value
	}
	if i := strings.LastIndexByte(value, '.'); i >= 0 {
		if !strings.HasSuffix(value[:i], "HttpStatus") && !strings.HasSuffix(value[:i], "HTTPStatus") {
			return ""
		}
		value = value[i+1:]
	}
	return codes[value]
}

// Go's net/http uses StatusNoContent where other frameworks use NO_CONTENT.
var goCodes = func() map[string]string {
	out := map[string]string{"NONAUTHORITATIVEINFO": "203"}
	for name, code := range codes {
		out[strings.ReplaceAll(name, "_", "")] = code
	}
	return out
}()

func GoConstant(name string) string {
	suffix, ok := strings.CutPrefix(name, "Status")
	if !ok {
		return ""
	}
	return goCodes[strings.ToUpper(suffix)]
}

// Set preserves an explicitly declared bodyless response instead of falling
// back to an implicit 200 during OpenAPI export.
func Set(ep *ir.Endpoint, code string, schema *ir.Schema) {
	if code == "" {
		if schema == nil {
			return
		}
		code = "200"
	}
	if code == "204" || code == "205" || code == "304" || code[0] == '1' {
		schema = nil
	}
	if ep.Responses == nil {
		ep.Responses = map[string]*ir.Schema{}
	}
	ep.Responses[code] = schema
}
