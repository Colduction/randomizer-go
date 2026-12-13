// Command ouigen regenerates oui_table.go from the IEEE MA-L registry.
//
// It downloads the registry CSV, keeps the assignments of a fixed allowlist of
// well-known vendors, takes the lowest few OUIs of each, and writes them as a
// sorted Go array. Every allowlisted vendor must match at least one row so
// registry renames are noticed.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const defaultURL = "https://standards-oui.ieee.org/oui/oui.csv"

// vendor pairs a display name with an anchored pattern over the registry's
// exact "Organization Name" column.
type vendor struct {
	match *regexp.Regexp
	name  string
}

func v(name, pattern string) vendor {
	return vendor{name: name, match: regexp.MustCompile("^(?:" + pattern + ")$")}
}

// vendors is the allowlist, matched against the exact organization names in
// the registry. Patterns are anchored, so an unrelated company that merely
// contains a vendor's name never matches.
var vendors = []vendor{
	v("AMD", `AMD|Advanced Micro Devices, Inc\.`),
	v("ASUS", `ASUSTek COMPUTER INC\.`),
	v("AVM", `AVM Audiovisuelles Marketing und Computersysteme GmbH|AVM GmbH`),
	v("Amazon", `Amazon Technologies Inc\.`),
	v("Apple", `Apple, Inc\.`),
	v("Arduino", `ARDUINO AG`),
	v("Arista", `Arista Networks|Arista Networks, Inc\.`),
	v("Bosch", `Robert Bosch GmbH`),
	v("Broadcom", `Broadcom|Broadcom Limited`),
	v("Brother", `Brother [Ii]ndustries, LTD\.`),
	v("Canon", `CANON INC\.`),
	v("Cisco", `Cisco Systems, Inc|Cisco Meraki`),
	v("Commscope", `Commscope`),
	v("D-Link", `D-Link International|D-Link Corporation`),
	v("DJI", `DJI BAIWANG TECHNOLOGY CO LTD`),
	v("Dell", `Dell Inc\.`),
	v("Epson", `Seiko Epson Corporation`),
	v("Ericsson", `Ericsson AB|Ericsson`),
	v("Espressif", `Espressif Inc\.`),
	v("Extreme Networks", `Extreme Networks, Inc\.`),
	v("Fitbit", `Fitbit, Inc\.`),
	v("Fortinet", `Fortinet, Inc\.`),
	v("Fujitsu", `FUJITSU LIMITED`),
	v("Garmin", `Garmin International`),
	v("Gigabyte", `GIGA-BYTE TECHNOLOGY CO\.,LTD\.`),
	v("Google", `Google, Inc\.`),
	v("GoPro", `GoPro`),
	v("H3C", `New H3C Technologies Co\., Ltd`),
	v("HP", `Hewlett Packard|HP Inc\.`),
	v("HPE", `Hewlett Packard Enterprise`),
	v("Hikvision", `Hangzhou Hikvision Digital Technology Co\.,Ltd\.`),
	v("Hisense", `HISENSE VISUAL TECHNOLOGY CO\.,LTD`),
	v("Hitachi", `Hitachi, Ltd\.`),
	v("Honeywell", `Honeywell`),
	v("Huawei", `HUAWEI TECHNOLOGIES CO\.,LTD|Huawei Device Co\., Ltd\.`),
	v("IBM", `IBM Corp|IBM`),
	v("Intel", `Intel Corporate|Intel Corporation`),
	v("Juniper", `Juniper Networks`),
	v("Konica Minolta", `KONICA MINOLTA HOLDINGS, INC\.`),
	v("Kyocera", `KYOCERA CORPORATION|KYOCERA Corporation`),
	v("LG", `LG Electronics \(Mobile Communications\)|LG Electronics`),
	v("Lenovo", `Lenovo Mobile Communication Technology Ltd\.|Lenovo`),
	v("Linksys", `Cisco-Linksys, LLC`),
	v("Logitech", `Logitech|Logitech, Inc`),
	v("MSI", `Micro-Star INTL CO\., LTD\.`),
	v("Marvell", `Marvell Semiconductors`),
	v("MediaTek", `MediaTek Inc`),
	v("Mellanox", `Mellanox Technologies, Inc\.`),
	v("Meta", `Meta Platforms, Inc\.`),
	v("Microsoft", `Microsoft Corporation`),
	v("MikroTik", `Routerboard\.com`),
	v("Motorola", `Motorola Mobility LLC, a Lenovo Company`),
	v("NEC", `NEC Platforms, Ltd\.|NEC Corporation`),
	v("NETGEAR", `NETGEAR`),
	v("NVIDIA", `NVIDIA Corporation`),
	v("NXP", `NXP Semiconductors|NXP Semiconductor \(Tianjin\) LTD\.`),
	v("Nintendo", `Nintendo Co\.,Ltd|Nintendo Co\., Ltd\.`),
	v("Nokia", `Nokia|Nokia Corporation`),
	v("Nordic Semiconductor", `Nordic Semiconductor ASA`),
	v("OPPO", `GUANGDONG OPPO MOBILE TELECOMMUNICATIONS CORP\.,LTD`),
	v("Oracle", `Oracle Corporation`),
	v("Palo Alto Networks", `Palo Alto Networks`),
	v("Panasonic", `Panasonic Corporation AVC Networks Company`),
	v("Philips", `Philips`),
	v("QNAP", `QNAP Systems, Inc\.`),
	v("Qualcomm", `Qualcomm Inc\.`),
	v("Raspberry Pi", `Raspberry Pi Trading Ltd|Raspberry Pi \(Trading\) Ltd|Raspberry Pi Foundation`),
	v("Realtek", `REALTEK SEMICONDUCTOR CORP\.`),
	v("Rockwell Automation", `Rockwell Automation`),
	v("Roku", `Roku, Inc\.?`),
	v("Ruckus", `Ruckus Wireless`),
	v("STMicroelectronics", `STMicro(?:e)?lectronics International NV`),
	v("Sagemcom", `Sagemcom Broadband SAS`),
	v("Samsung", `Samsung Electronics Co\.,Ltd`),
	v("Schneider Electric", `Schneider Electric`),
	v("Sharp", `SHARP Corporation`),
	v("Siemens", `Siemens AG|SIEMENS AG`),
	v("Silicon Labs", `Silicon Laboratories`),
	v("Sonos", `Sonos, Inc\.`),
	v("Sony", `Sony Corporation|Sony Interactive Entertainment Inc\.`),
	v("Super Micro", `Super Micro Computer, Inc\.`),
	v("Synology", `Synology Incorporated`),
	v("TCL", `TCL King Electrical Appliances\(Huizhou\)Co\.,Ltd`),
	v("TP-Link", `TP-LINK TECHNOLOGIES CO\.,LTD\.|TP-Link Systems Inc\.?`),
	v("Tesla", `Tesla,Inc\.`),
	v("Texas Instruments", `Texas Instruments`),
	v("Toshiba", `Toshiba`),
	v("Ubiquiti", `Ubiquiti Inc`),
	v("VMware", `VMware, Inc\.`),
	v("Vizio", `Vizio, Inc`),
	v("Xerox", `XEROX CORPORATION|Xerox Corporation`),
	v("Xiaomi", `Xiaomi Communications Co Ltd`),
	v("ZTE", `zte corporation`),
	v("Zebra", `Zebra Technologies Inc\.?`),
	v("eero", `eero inc\.`),
	v("vivo", `vivo Mobile Communication Co\., Ltd\.`),
}

const ouiSize = 3

// entry is one selected assignment.
type entry struct {
	vendor string
	org    string
	oui    [ouiSize]byte
}

func main() {
	var (
		output    = flag.String("o", "oui_table.go", "output file")
		url       = flag.String("url", defaultURL, "IEEE MA-L CSV URL")
		perVendor = flag.Int("per-vendor", 3, "assignments kept per vendor")
	)
	flag.Parse()
	if err := run(*output, *url, *perVendor); err != nil {
		fmt.Fprintln(os.Stderr, "ouigen:", err)
		os.Exit(1)
	}
}

// The IEEE registry answers 418 to Go's default User-Agent.
func run(output, url string, perVendor int) (err error) {
	if perVendor < 1 {
		return errors.New("per-vendor must be positive")
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "curl/8.0 (randomizer-go ouigen)")
	client := http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	records, err := readRegistry(resp.Body)
	if err != nil {
		return err
	}
	entries, err := selectOUIs(records, vendors, perVendor)
	if err != nil {
		return err
	}
	src, err := render(entries, url)
	if err != nil {
		return err
	}
	return os.WriteFile(output, src, 0o644)
}

// readRegistry parses the registry CSV, returning the MA-L rows as
// (assignment, organization) pairs.
func readRegistry(r io.Reader) ([][2]string, error) {
	reader := csv.NewReader(r)
	reader.ReuseRecord = true
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	if len(header) < 3 || header[0] != "Registry" || header[1] != "Assignment" || header[2] != "Organization Name" {
		return nil, fmt.Errorf("unexpected header %q", header)
	}
	var rows [][2]string
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		if len(record) < 3 || record[0] != "MA-L" {
			continue
		}
		rows = append(rows, [2]string{strings.ToUpper(strings.TrimSpace(record[1])), strings.TrimSpace(record[2])})
	}
}

// selectOUIs keeps, for every vendor, the perVendor lowest universal unicast
// assignments whose organization matches, sorted by value.
func selectOUIs(rows [][2]string, vendors []vendor, perVendor int) ([]entry, error) {
	if perVendor < 1 {
		return nil, errors.New("per-vendor must be positive")
	}
	byVendor := make([][]entry, len(vendors))
	for _, row := range rows {
		for i, vend := range vendors {
			if !vend.match.MatchString(row[1]) {
				continue
			}
			var oui [ouiSize]byte
			if len(row[0]) != hex.EncodedLen(ouiSize) {
				return nil, fmt.Errorf("assignment %q: bad OUI length", row[0])
			}
			if _, err := hex.Decode(oui[:], []byte(row[0])); err != nil {
				return nil, fmt.Errorf("assignment %q: bad OUI", row[0])
			}
			if oui[0]&0x03 == 0 {
				byVendor[i] = append(byVendor[i], entry{oui: oui, vendor: vend.name, org: row[1]})
			}
			break
		}
	}
	var entries []entry
	for i, vend := range vendors {
		list := byVendor[i]
		if len(list) == 0 {
			return nil, fmt.Errorf("vendor %q matched no registry row", vend.name)
		}
		slices.SortFunc(list, compareOUI)
		list = slices.CompactFunc(list, func(a, b entry) bool { return a.oui == b.oui })
		entries = append(entries, list[:min(perVendor, len(list))]...)
	}
	slices.SortFunc(entries, compareOUI)
	for i := 1; i < len(entries); i++ {
		if entries[i].oui == entries[i-1].oui {
			return nil, fmt.Errorf("assignment %x has conflicting vendors %q and %q", entries[i].oui, entries[i-1].vendor, entries[i].vendor)
		}
	}
	return entries, nil
}

func compareOUI(a, b entry) int { return bytes.Compare(a.oui[:], b.oui[:]) }

var byteLiterals = func() (values [256]string) {
	for i := range values {
		values[i] = fmt.Sprintf("0x%02x", i)
	}
	return values
}()

// A tableRow keeps the syntax nodes and their backing arrays together so
// the whole table can be allocated in one slice.
type tableRow struct {
	elements [ouiSize]ast.Expr
	list     [1]*ast.Comment
	octets   [ouiSize]ast.BasicLit
	note     ast.Comment
	group    ast.CommentGroup
	literal  ast.CompositeLit
}

// render builds the table directly in the syntax tree. The line offsets
// let the Go printer keep each assignment and its comment on the same line.
func render(entries []entry, url string) ([]byte, error) {
	const separator = token.Pos(len(", "))
	const fixedLines = 7
	fset := token.NewFileSet()
	base := token.Pos(fset.Base())
	lines := make([]int, 1, len(entries)+fixedLines)
	lineAfter := func(pos token.Pos, breaks int) token.Pos {
		for range breaks {
			pos++
			lines = append(lines, int(pos-base))
		}
		return pos
	}

	header := &ast.Comment{Slash: base, Text: "// Code generated by internal/ouigen from " + url + "; DO NOT EDIT."}
	file := &ast.File{
		Package:  lineAfter(header.End(), 2),
		Name:     ast.NewIdent("randomizer"),
		Comments: make([]*ast.CommentGroup, len(entries)+2),
	}
	file.Name.NamePos = file.Package + token.Pos(len("package "))
	doc := &ast.Comment{
		Slash: lineAfter(file.Name.End(), 2),
		Text:  "// realOUIs are universal unicast OUIs of well-known vendors from the IEEE MA-L registry, sorted ascending.",
	}
	file.Comments[0] = &ast.CommentGroup{List: []*ast.Comment{header}}
	file.Comments[1] = &ast.CommentGroup{List: []*ast.Comment{doc}}
	table := &ast.CompositeLit{
		Type: &ast.ArrayType{
			Len: &ast.Ellipsis{},
			Elt: &ast.ArrayType{
				Len: &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(ouiSize)},
				Elt: ast.NewIdent("byte"),
			},
		},
		Lbrace: lineAfter(doc.End(), 1),
		Elts:   make([]ast.Expr, len(entries)),
	}
	file.Decls = []ast.Decl{&ast.GenDecl{
		Doc:    file.Comments[1],
		TokPos: table.Lbrace,
		Tok:    token.VAR,
		Specs: []ast.Spec{&ast.ValueSpec{
			Names:  []*ast.Ident{ast.NewIdent("realOUIs")},
			Values: []ast.Expr{table},
		}},
	}}

	rows := make([]tableRow, len(entries))
	pos := lineAfter(table.Lbrace+1, 1)
	for i, e := range entries {
		r := &rows[i]
		r.literal.Lbrace = pos
		r.literal.Elts = r.elements[:]
		pos++
		for j, b := range e.oui {
			r.octets[j] = ast.BasicLit{ValuePos: pos, Kind: token.INT, Value: byteLiterals[b]}
			r.elements[j] = &r.octets[j]
			pos = r.octets[j].End() + separator
		}
		r.literal.Rbrace = pos - separator
		table.Elts[i] = &r.literal
		r.note = ast.Comment{Slash: r.literal.End() + separator, Text: "// " + e.vendor + " (" + e.org + ")"}
		r.list[0] = &r.note
		r.group.List = r.list[:]
		file.Comments[i+2] = &r.group
		pos = lineAfter(r.note.End(), 1)
	}
	table.Rbrace = pos

	for i, group := range file.Comments {
		text := group.List[0].Text
		if !utf8.ValidString(text) || strings.ContainsAny(text, "\r\n\x00\uFEFF") {
			return nil, fmt.Errorf("invalid text in generated comment %d", i+1)
		}
	}
	size := int(table.End() - base)
	if !fset.AddFile("oui_table.go", -1, size).SetLines(lines) {
		return nil, errors.New("invalid generated line offsets")
	}
	var buf bytes.Buffer
	buf.Grow(size + len(entries) + 64)
	if err := format.Node(&buf, fset, file); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
