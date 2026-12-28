package gunicorn

import (
	"github.com/AngeloRubens/dock2nano/internal/spec/django"
	"github.com/AngeloRubens/dock2nano/internal/spec/pyserver"
	"github.com/AngeloRubens/dock2nano/internal/spec/uvicorn"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// adviceIn is the advice of the card of the server that the command line starts.
func adviceIn(program string, argv []string, cwd string, read trace.FileReader) (pyserver.Advice, bool) {
	if a, ok := django.Advise(program, argv); ok {
		return a, true
	}
	if a, ok := uvicorn.Advise(program, argv); ok {
		return a, true
	}
	return Advise(program, argv, cwd, read)
}

// advice is adviceIn with no file of the image.
func advice(program string, argv []string) (pyserver.Advice, bool) {
	return adviceIn(program, argv, "", nil)
}
