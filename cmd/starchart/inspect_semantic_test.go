package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/code"
)

func TestInspectQueryFlags(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		valid bool
	}{
		{[]string{"-path", "-symbol=a/b.F", "a/b", "a/c"}, false},
		{[]string{"-path", "-type=a/b.T", "-interface=a/b.I", "a/b", "a/c"}, false},
		{[]string{"-path", "-type=a/b.T", "a/b", "a/c"}, false},
		{[]string{"-path", "-interface=a/b.I", "a/b", "a/c"}, false},
		{[]string{"-symbol", "a/b.F"}, true}, {[]string{"-symbol=a/b.T.M", "-tests", "-json"}, true},
		{[]string{"-symbol=", "-symbol=a/b.F", "--"}, false},
		{[]string{"-type=a/b.T", "-interface", "a/b.I", "-tests", "-tests=false"}, true},
		{[]string{"-type=", "-type=a/b.T", "-interface=a/b.I"}, false},
		{[]string{"-type=a/b.T", "-interface=", "-interface=a/b.I"}, false},
		{[]string{"-symbol=a/b.F", "-symbol=a/b.T.M"}, true},
		{[]string{"-symbol="}, false}, {[]string{"-symbol=a/b.F", "-symbol="}, false},
		{[]string{"-type=a/b.T"}, false}, {[]string{"-interface=a/b.I"}, false},
		{[]string{"-symbol=a/b.F", "-type=a/b.T", "-interface=a/b.I"}, false},
		{[]string{"-type=a/b.T", "-interface=a/b.I", "-tests"}, false},
		{[]string{"-symbol=../private-marker.X"}, false}, {[]string{"-symbol=a/b.F", "operand"}, false},
	} {
		opts, err := parseInspect(tc.args)
		if (err == nil) != tc.valid {
			t.Errorf("parse(%v) = %+v, %v", tc.args, opts, err)
		}
		if !tc.valid {
			var out, errOut bytes.Buffer
			status := runInspect(t.Context(), tc.args, nil, "/no/such/private-marker", &out, &errOut)
			if status != 2 || out.Len() != 0 || errOut.String() != "starchart inspect: invalid arguments\n"+wantInspectHelp {
				t.Errorf("invalid query %v = %d, %q, %q", tc.args, status, out.String(), errOut.String())
			}
		}
	}
}

func TestInspectLastSelector(t *testing.T) {
	opts, err := parseInspect([]string{"-symbol=a/b.F", "-symbol=a/b.T.M"})
	want, parseErr := code.ParseSelector("a/b.T.M", true)
	if err != nil || parseErr != nil || opts.symbol != want {
		t.Fatalf("last selector = %+v, %v", opts, err)
	}
	opts, err = parseInspect([]string{"-type=a/b.Old", "-type=a/b.T", "-interface=a/b.Old", "-interface=a/b.I"})
	typ, _ := code.ParseSelector("a/b.T", false)
	iface, _ := code.ParseSelector("a/b.I", false)
	if err != nil || opts.typ != typ || opts.iface != iface {
		t.Fatalf("last comparison selectors = %+v, %v", opts, err)
	}
}

func TestSemanticReport(t *testing.T) {
	d := code.InspectionDeclaration{Package: code.InspectionIdentity{Path: "example.com/m", Variant: "production"}, Kind: "type", Name: "T", Site: &code.InspectionSite{File: "p.go", Line: 2, Column: 6}}
	s := code.SymbolInspection{Version: "1", Query: "symbol", Scope: code.InspectionScope{Module: "example.com/m"}, Gaps: []string{}, Results: []code.InspectionSymbolResult{{Declaration: d, References: []code.InspectionReference{}}}}
	i := code.ImplementsInspection{Version: "1", Query: "implements", Scope: s.Scope, Gaps: []string{}, Type: d, Interface: d, Value: new(false), Pointer: new(true)}
	escapedDeclaration := d
	escapedDeclaration.Name = "T\"\n\x01"
	escapedDeclaration.Site = &code.InspectionSite{File: "p\"\n\x01.go", Line: 2, Column: 6}
	escaped := s
	escaped.Results = []code.InspectionSymbolResult{{Declaration: escapedDeclaration, References: []code.InspectionReference{{Package: d.Package, Site: *escapedDeclaration.Site, Use: "reference", From: code.InspectionFrom{Kind: "func", Name: &escapedDeclaration.Name, Line: new(2), Column: new(6)}}}}}
	scope := `{"module":"example.com/m","goVersion":null,"goos":null,"goarch":null,"tags":null,"cgo":null,"tests":false}`
	declaration := `{"package":{"path":"example.com/m","variant":"production","forTest":null},"kind":"type","receiver":null,"name":"T","site":{"file":"p.go","line":2,"column":6}}`
	escapedDecl := `{"package":{"path":"example.com/m","variant":"production","forTest":null},"kind":"type","receiver":null,"name":"T\"\n\u0001","site":{"file":"p\"\n\u0001.go","line":2,"column":6}}`
	escapedRef := `{"package":{"path":"example.com/m","variant":"production","forTest":null},"site":{"file":"p\"\n\u0001.go","line":2,"column":6},"use":"reference","from":{"kind":"func","receiver":null,"name":"T\"\n\u0001","line":2,"column":6}}`
	header := "scope \"example.com/m\" go=null goos=null goarch=null tags=null cgo=null tests=false\ngaps []\n"
	for _, format := range []bool{false, true} {
		t.Run(map[bool]string{false: "text", true: "json"}[format], func(t *testing.T) {
			for _, tc := range []struct {
				name, want string
				render     func(io.Writer) error
			}{
				{"symbol", map[bool]string{true: `{"version":"1","query":"symbol","scope":` + scope + `,"gaps":[],"results":[{"declaration":` + declaration + `,"references":[]}]}` + "\n", false: "query \"symbol\" version=\"1\"\n" + header + "declaration {\"path\":\"example.com/m\",\"variant\":\"production\",\"forTest\":null} \"type\" null \"T\" {\"file\":\"p.go\",\"line\":2,\"column\":6}\n"}[format], func(w io.Writer) error { return renderSymbolInspection(w, s, format) }},
				{"implements", map[bool]string{true: `{"version":"1","query":"implements","scope":` + scope + `,"gaps":[],"type":` + declaration + `,"interface":` + declaration + `,"value":false,"pointer":true}` + "\n", false: "query \"implements\" version=\"1\"\n" + header + "type " + declaration + "\ninterface " + declaration + "\nvalue false pointer true\n"}[format], func(w io.Writer) error { return renderImplementsInspection(w, i, format) }},
				{"escaped symbol", map[bool]string{true: `{"version":"1","query":"symbol","scope":` + scope + `,"gaps":[],"results":[{"declaration":` + escapedDecl + `,"references":[` + escapedRef + `]}]}` + "\n", false: "query \"symbol\" version=\"1\"\n" + header + `declaration {"path":"example.com/m","variant":"production","forTest":null} "type" null "T\"\n\u0001" {"file":"p\"\n\u0001.go","line":2,"column":6}` + "\n" + `  reference {"path":"example.com/m","variant":"production","forTest":null} {"file":"p\"\n\u0001.go","line":2,"column":6} "reference" from={"kind":"func","receiver":null,"name":"T\"\n\u0001","line":2,"column":6}` + "\n"}[format], func(w io.Writer) error { return renderSymbolInspection(w, escaped, format) }},
			} {
				t.Run(tc.name, func(t *testing.T) {
					checkSemanticRendering(t, tc.render, tc.want, format)
				})
			}
		})
	}
}

func TestSemanticWrites(t *testing.T) {
	for _, format := range []bool{false, true} {
		for _, large := range []bool{false, true} {
			name := "example.com/m"
			if large {
				name = strings.Repeat("m", 16000)
			}
			s := code.SymbolInspection{Version: "1", Query: "symbol", Scope: code.InspectionScope{Module: name}, Results: []code.InspectionSymbolResult{{References: []code.InspectionReference{{Use: "value", From: code.InspectionFrom{Kind: "package"}}}}}}
			i := code.ImplementsInspection{Version: "1", Query: "implements", Scope: s.Scope}
			for _, render := range []func(io.Writer) error{func(w io.Writer) error { return renderSymbolInspection(w, s, format) }, func(w io.Writer) error { return renderImplementsInspection(w, i, format) }} {
				checkSemanticWrites(t, render)
			}
		}
	}
}

func TestInspectQueryContract(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOENV", "off")
	t.Setenv("GH_TOKEN", "")
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "dotted"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/m\n\ngo 1.27.0\nrequire example.com/m.T v0.0.0\nreplace example.com/m.T => ./dotted\n")
	writeFile(t, filepath.Join(dir, "p.go"), "package m\nimport _ \"example.com/m.T\"\ntype T struct{}\nfunc (*T) M(){}\ntype I interface{M()}\ntype G[A any] struct{}\nfunc F(PRIVATE_SIGNATURE_MARKER ...int){}\nconst C = \"PRIVATE_CONSTANT_MARKER\"\nfunc Generic[A any](){}\nfunc Body(){ _ = \"PRIVATE_BODY_MARKER\"; F(); Generic[struct{ PRIVATE_TYPE_ARGUMENT_MARKER int }]() }\n")
	writeFile(t, filepath.Join(dir, "dotted", "go.mod"), "module example.com/m.T\n\ngo 1.27.0\n")
	writeFile(t, filepath.Join(dir, "dotted", "p.go"), "package dotted\nfunc M(){}\n")
	for _, format := range []string{"-json=true", "-json=false"} {
		for _, tc := range []struct {
			args       []string
			status     int
			diagnostic string
		}{
			{[]string{"-symbol=example.com/m.F"}, 0, ""},
			{[]string{"-symbol=example.com/m.C"}, 0, ""},
			{[]string{"-symbol=example.com/m.Generic"}, 0, ""},
			{[]string{"-type=example.com/m.T", "-interface=example.com/m.I"}, 0, ""},
			{[]string{"-type=example.com/m.G", "-interface=example.com/m.I"}, 0, ""},
			{[]string{"-symbol=example.com/m.Missing"}, 1, "no matching declaration in the active build"},
			{[]string{"-symbol=example.com/m.T.M"}, 1, "ambiguous declaration"},
			{[]string{"-type=example.com/m.F", "-interface=example.com/m.T"}, 1, "no matching declaration in the active build"},
			{[]string{"-type=example.com/m.T", "-interface=example.com/m.T"}, 1, "interface selector names no interface"},
			{[]string{"-type=example.com/m.Missing", "-interface=example.com/m.T"}, 1, "no matching declaration in the active build"},
		} {
			checkInspectQuery(t, dir, format, tc.args, tc.status, tc.diagnostic)
		}
	}
	writeFile(t, filepath.Join(dir, "broken.go"), "package m\nvar _ = PRIVATE_LOAD_MARKER\n")
	for _, format := range []string{"-json=true", "-json=false"} {
		checkInspectQuery(t, dir, format, []string{"-symbol=example.com/m.F"}, 1, "check the Go build and its dependencies")
	}
	for _, args := range [][]string{{"inspect", "-symbol="}, {"inspect", "-type=example.com/m.T"}, {"inspect", "-symbol=../private-marker.X"}} {
		var out, errOut bytes.Buffer
		if status := run(t.Context(), args, nil, "/no/such/private-marker", testEnv(""), &out, &errOut); status != 2 || out.Len() != 0 || !strings.HasPrefix(errOut.String(), "starchart inspect: invalid arguments\n") {
			t.Fatalf("argument rejection=%d %q %q", status, out.String(), errOut.String())
		}
	}
}

func checkSemanticRendering(t *testing.T, render func(io.Writer) error, want string, jsonOutput bool) {
	t.Helper()
	var out bytes.Buffer
	if err := render(&out); err != nil {
		t.Fatal(err)
	}
	if out.String() != want {
		t.Fatalf("report=%q want %q", out.String(), want)
	}
	if jsonOutput && !json.Valid(out.Bytes()) {
		t.Fatal("invalid JSON report")
	}
	for budget := range out.Len() {
		if err := render(&budgetInspectionWriter{remaining: budget}); err == nil {
			t.Fatalf("swallowed error at %d", budget)
		}
	}
}

func checkSemanticWrites(t *testing.T, render func(io.Writer) error) {
	t.Helper()
	for _, writer := range []io.Writer{failWriter{}, shortInspectWriter{}} {
		var errOut bytes.Buffer
		if status := writeInspection(t.Context(), render, writer, &errOut); status != 1 || errOut.String() != "starchart inspect: cannot write report\n" {
			t.Fatalf("write=%d %q", status, errOut.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errOut bytes.Buffer
	if status := writeInspection(ctx, render, &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: inspection canceled\n" {
		t.Fatalf("canceled=%d %q %q", status, out.String(), errOut.String())
	}
}

func checkInspectQuery(t *testing.T, dir, format string, args []string, wantStatus int, diagnostic string) {
	t.Helper()
	var out, errOut bytes.Buffer
	args = append(append([]string{"inspect", format}, args...), "--")
	status := run(t.Context(), args, nil, dir, testEnv(""), &out, &errOut)
	wantErr := ""
	if diagnostic != "" {
		wantErr = "starchart inspect: " + diagnostic + "\n"
	}
	if status != wantStatus || errOut.String() != wantErr || (out.Len() == 0) != (wantStatus != 0) {
		t.Fatalf("run(%v)=%d %q %q", args, status, out.String(), errOut.String())
	}
	for _, private := range []string{dir, "PRIVATE_CONSTANT_MARKER", "PRIVATE_BODY_MARKER", "PRIVATE_SIGNATURE_MARKER", "PRIVATE_TYPE_ARGUMENT_MARKER", "PRIVATE_LOAD_MARKER", "GH_TOKEN"} {
		if strings.Contains(out.String()+errOut.String(), private) {
			t.Fatalf("disclosed %s", private)
		}
	}
}
