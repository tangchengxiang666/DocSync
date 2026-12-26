package main

import (
	"bufio"
	"io"

	"github.com/tangchengxiang666/DocSync/internal/fileutil"
)

// A flush surfaces errors from text renderers that do not return write errors.
func writeOutput(path string, stdout io.Writer, render func(io.Writer) error) error {
	write := func(w io.Writer) error {
		buf := bufio.NewWriter(w)
		if err := render(buf); err != nil {
			return err
		}
		return buf.Flush()
	}
	if path != "" {
		return fileutil.Write(path, write)
	}
	return write(stdout)
}

func writeBytes(path string, stdout io.Writer, data []byte) error {
	if path != "" {
		return fileutil.WriteFile(path, data)
	}
	n, err := stdout.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}
