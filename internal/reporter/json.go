package reporter

import (
	"encoding/json"
	"io"

	"github.com/tangchengxiang666/DocSync/internal/diff"
)

func WriteJSON(w io.Writer, report *diff.Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}