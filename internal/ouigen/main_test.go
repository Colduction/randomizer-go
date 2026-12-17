package main

import (
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

const fixture = `Registry,Assignment,Organization Name,Organization Address
MA-L,3C22FB,"Apple, Inc.",1 Infinite Loop Cupertino CA US 95014
MA-L,001B21,Intel Corporate,"Lot 8, Jalan Hi-Tech 2/3  Kulim Kedah MY 09000 "
MA-L,000C29,"VMware, Inc.",3401 Hillview Avenue PALO ALTO CA US 94304
MA-L,005056,"VMware, Inc.",3401 Hillview Avenue PALO ALTO CA US 94304
MA-L,001C14,"VMware, Inc.",3401 Hillview Avenue PALO ALTO CA US 94304
MA-L,0A1B2C,Intel Corporate,local bit set must be skipped
MA-M,70B3D5,Intelbras,not MA-L and not an exact match
`

func TestSelectOUIs(t *testing.T) {
	rows, err := readRegistry(strings.NewReader(fixture))
	if err != nil {
		t.Fatal(err)
	}
	list := []vendor{newVendor("Apple", "Apple, Inc."), newVendor("Intel", `Intel Corporate`), newVendor("VMware", "VMware, Inc.")}
	entries, err := selectOUIs(rows, list, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := [][3]byte{{0x00, 0x0c, 0x29}, {0x00, 0x1b, 0x21}, {0x00, 0x1c, 0x14}, {0x3c, 0x22, 0xfb}}
	if len(entries) != len(want) {
		t.Fatalf("selected %d entries, want %d", len(entries), len(want))
	}
	for i, e := range entries {
		if e.oui != want[i] {
			t.Fatalf("entry %d = %x, want %x", i, e.oui, want[i])
		}
	}
	if _, err := selectOUIs(rows, append(list, newVendor("Missing", `Nobody`)), 2); err == nil {
		t.Fatal("unmatched vendor did not fail")
	}
}

func TestRender(t *testing.T) {
	entries := []entry{
		{oui: [3]byte{0, 1, 0x0f}, vendor: "Example", org: "Example // R&D"},
		{oui: [3]byte{0x3c, 0x22, 0xfb}, vendor: "Apple", org: "Apple, Inc."},
		{oui: [3]byte{0xfc, 0xfe, 0xff}, vendor: "Unicode", org: "Caf\u00e9"},
	}
	for n := 0; n <= len(entries); n++ {
		src, err := render(entries[:n], defaultURL)
		if err != nil {
			t.Fatal(err)
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "oui_table.go", src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if !ast.IsGenerated(file) || file.Name.Name != "randomizer" || len(file.Decls) != 1 || len(file.Comments) != n+2 {
			t.Fatalf("invalid generated file:\n%s", src)
		}
		pkg, err := new(types.Config).Check("randomizer", fset, []*ast.File{file}, nil)
		if err != nil {
			t.Fatal(err)
		}
		table := pkg.Scope().Lookup("realOUIs")
		if table == nil || !types.Identical(table.Type(), types.NewArray(types.NewArray(types.Typ[types.Byte], 3), int64(n))) {
			t.Fatalf("unexpected table: %v", table)
		}
		const want = "{0x00, 0x01, 0x0f}, // Example (Example // R&D)\n" +
			"\t{0x3c, 0x22, 0xfb}, // Apple (Apple, Inc.)\n" +
			"\t{0xfc, 0xfe, 0xff}, // Unicode (Caf\u00e9)\n"
		if n == len(entries) && !strings.Contains(string(src), want) {
			t.Fatalf("unexpected rows:\n%s", src)
		}
	}
}

func TestRenderInvalidComments(t *testing.T) {
	for _, bad := range []string{"\nvar injected = true", "\r", "\x00", "\xff", "\uFEFF"} {
		if src, err := render(nil, bad); err == nil || src != nil {
			t.Fatalf("accepted registry URL %q", bad)
		}
		for _, e := range []entry{{vendor: bad}, {org: bad}} {
			if src, err := render([]entry{e}, defaultURL); err == nil || src != nil {
				t.Fatalf("accepted entry %+v", e)
			}
		}
	}
}

func TestWriteTableErrors(t *testing.T) {
	const source = "package randomizer"
	file, err := parser.ParseFile(token.NewFileSet(), "oui_table.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, lines := range [][]int{{0, 0}, {0, 2, 1}, {0, len(source)}} {
		var dst strings.Builder
		err := writeTable(&dst, token.NewFileSet(), file, lines)
		if err == nil || !strings.Contains(err.Error(), "line offsets") || dst.Len() != 0 {
			t.Fatalf("lines %v produced %q, error %v", lines, dst.String(), err)
		}
	}
	r, w := io.Pipe()
	if err := r.CloseWithError(io.ErrShortWrite); err != nil {
		t.Fatal(err)
	}
	err = writeTable(w, token.NewFileSet(), file, []int{0})
	if closeErr := w.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("formatter write error = %v", err)
	}
}

type failingCloseBody func([]byte) (int, error)

func (b failingCloseBody) Read(p []byte) (int, error) { return b(p) }

func (failingCloseBody) Close() error { return io.ErrClosedPipe }

func TestReadResponseCloseError(t *testing.T) {
	resp := &http.Response{StatusCode: http.StatusOK, Body: failingCloseBody(strings.NewReader(fixture).Read)}
	if rows, err := readResponse(defaultURL, resp); rows != nil || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("close failure returned %v, %v", rows, err)
	}
	resp.Body = failingCloseBody(iotest.ErrReader(io.ErrUnexpectedEOF).Read)
	if rows, err := readResponse(defaultURL, resp); rows != nil || !errors.Is(err, io.ErrUnexpectedEOF) || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("combined read and close failure returned %v, %v", rows, err)
	}
	resp.StatusCode, resp.Status = http.StatusServiceUnavailable, "503 Service Unavailable"
	resp.Body = failingCloseBody(iotest.ErrReader(io.ErrUnexpectedEOF).Read)
	if rows, err := readResponse(defaultURL, resp); rows != nil || !errors.Is(err, io.ErrClosedPipe) || errors.Is(err, io.ErrUnexpectedEOF) || !strings.Contains(err.Error(), resp.Status) {
		t.Fatalf("combined status and close failure returned %v, %v", rows, err)
	}
}

func TestRegistryErrors(t *testing.T) {
	for _, assignment := range []string{"", "00112233", "00112", "GG1122"} {
		if _, err := selectOUIs([][2]string{{assignment, "Apple"}}, []vendor{newVendor("Apple", "Apple")}, 1); err == nil {
			t.Fatalf("accepted %q", assignment)
		}
	}
	output := filepath.Join(t.TempDir(), "table.go")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	for _, limit := range []int{-1, 0, 1} {
		err := run(output, server.URL, limit)
		want := "per-vendor"
		if limit > 0 {
			want = "503"
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("limit %d: got %v, want %s", limit, err, want)
		}
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("unexpected output status: %v", err)
	}
}

func TestRegistryRows(t *testing.T) {
	for _, input := range []string{"", "invalid,header,columns"} {
		if _, err := readRegistry(strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
	r := io.MultiReader(strings.NewReader(fixture), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, err := readRegistry(r); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated registry: %v", err)
	}
	rows, err := readRegistry(strings.NewReader(fixture + "MA-L, 000c29 ,VMware Inc.,unused\n"))
	if err != nil || rows[len(rows)-1][0] != "000C29" {
		t.Fatalf("normalized rows %v: %v", rows, err)
	}
}

func TestRegistryDuplicateAssignments(t *testing.T) {
	rows := [][2]string{{"000001", "A"}, {"000001", "A"}, {"000002", "A"}}
	list := []vendor{newVendor("A", "A")}
	for _, limit := range []int{-1, 0} {
		if _, err := selectOUIs(rows, list, limit); err == nil {
			t.Fatalf("accepted %d assignments", limit)
		}
	}
	entries, err := selectOUIs(rows, list, 2)
	if err != nil || len(entries) != 2 || entries[1].oui[2] != 2 {
		t.Fatalf("entries %v: %v", entries, err)
	}
	rows = append(rows, [2]string{"000001", "B"})
	if _, err := selectOUIs(rows, append(list, newVendor("B", "B")), 2); err == nil {
		t.Fatal("accepted conflicting registry assignments")
	}
	if _, err := selectOUIs(rows, append(list, newVendor("B", "A", "B")), 2); err == nil {
		t.Fatal("accepted conflicting organization names")
	}
	for _, org := range []string{"a", "AB", "Company A", "A Company", ""} {
		if _, err := selectOUIs([][2]string{{"000001", org}}, list, 1); err == nil {
			t.Fatalf("matched organization %q", org)
		}
	}
}

func TestCommand(t *testing.T) {
	if os.Getenv("OUIGEN_TEST_BAD_LIMIT") == "1" {
		os.Args = []string{"ouigen", "-per-vendor=0"}
		main()
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCommand$")
	cmd.Env = append(os.Environ(), "OUIGEN_TEST_BAD_LIMIT=1")
	data, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(data), "ouigen: per-vendor must be positive") {
		t.Fatalf("bad limit returned %v, output %q", err, data)
	}

	var registry strings.Builder
	writer := csv.NewWriter(&registry)
	if err := writer.Write([]string{"Registry", "Assignment", "Organization Name"}); err != nil {
		t.Fatal(err)
	}
	var count int
	for _, vend := range vendors {
		for _, org := range vend.organizations {
			if err := writer.Write([]string{"MA-L", fmt.Sprintf("%06X", count), org}); err != nil {
				t.Fatal(err)
			}
			count++
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.WriteString(w, registry.String()); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	output := filepath.Join(t.TempDir(), "table.go")
	args, flags := os.Args, flag.CommandLine
	t.Cleanup(func() { os.Args, flag.CommandLine = args, flags })
	os.Args = []string{"ouigen", "-o", output, "-url", server.URL, "-per-vendor", fmt.Sprint(count)}
	flag.CommandLine = flag.NewFlagSet("ouigen", flag.ContinueOnError)
	main()
	data, err = os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "}, // "); got != count {
		t.Fatalf("generated %d assignments, want %d", got, count)
	}
}

func TestRunRegistry(t *testing.T) {
	original := vendors
	vendors = []vendor{newVendor("Intel", "Intel Corporate")}
	t.Cleanup(func() { vendors = original })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.UserAgent(), "ouigen") {
			http.Error(w, "missing user agent", http.StatusTeapot)
			return
		}
		switch r.URL.Path {
		case "/bad":
			http.Error(w, "invalid", http.StatusOK)
		case "/missing":
			http.Error(w, "Registry,Assignment,Organization Name", http.StatusOK)
		default:
			if _, err := w.Write([]byte(fixture)); err != nil {
				t.Error(err)
			}
		}
	}))
	defer server.Close()
	output := filepath.Join(t.TempDir(), "table.go")
	if err := run(output, server.URL, 1); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(output)
	if err != nil || !strings.Contains(string(src), "{0x00, 0x1b, 0x21}") {
		t.Fatalf("generated output %q: %v", src, err)
	}
	for _, url := range []string{":", "bad-scheme://registry", server.URL + "/missing", server.URL + "/bad"} {
		if err := run(output, url, 1); err == nil {
			t.Fatalf("accepted %q", url)
		}
	}
	if err := run(t.TempDir(), server.URL, 1); err == nil {
		t.Fatal("accepted directory as output file")
	}
	vendors[0].name = "invalid\ncomment"
	if err := run(output, server.URL, 1); err == nil || !strings.Contains(err.Error(), "invalid text") {
		t.Fatalf("invalid vendor name returned %v", err)
	}
	after, err := os.ReadFile(output)
	if err != nil || string(src) != string(after) {
		t.Fatalf("failed generation changed output: %v", err)
	}
}

func BenchmarkSelectOUIs(b *testing.B) {
	list := make([]vendor, len(vendors))
	rows := make([][2]string, 4096)
	for i := range list {
		name := fmt.Sprintf("Vendor %d", i)
		list[i] = newVendor(name, name)
		rows[i] = [2]string{fmt.Sprintf("%06X", i), name}
	}
	for i := len(list); i < len(rows); i++ {
		rows[i] = [2]string{"000000", "Unlisted organization"}
	}
	b.ReportAllocs()
	for b.Loop() {
		got, err := selectOUIs(rows, list, 3)
		if err != nil || len(got) != len(list) {
			b.Fatalf("selected %d vendors, want %d, error %v", len(got), len(list), err)
		}
	}
}

func BenchmarkRender(b *testing.B) {
	entries := make([]entry, 280)
	for i := range entries {
		entries[i] = entry{oui: [3]byte{0x3c, byte(i >> 8), byte(i)}, vendor: "Apple", org: "Apple, Inc."}
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := render(entries, defaultURL); err != nil {
			b.Fatal(err)
		}
	}
}
