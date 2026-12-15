package reporter

import (
	"encoding/json"
	"io"

	"github.com/docsync/docsync/internal/diff"
)

func WriteJSON(w io.Writer, report *diff.Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}