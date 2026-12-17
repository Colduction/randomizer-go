// Ouigen regenerates oui_table.go from the IEEE MA-L registry.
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
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const defaultURL = "https://standards-oui.ieee.org/oui/oui.csv"

type vendor struct {
	name          string
	organizations []string
}

func newVendor(name string, organizations ...string) vendor {
	return vendor{name: name, organizations: organizations}
}

var vendors = []vendor{
	newVendor("AMD", "AMD", "Advanced Micro Devices, Inc."),
	newVendor("ASUS", "ASUSTek COMPUTER INC."),
	newVendor("AVM", "AVM Audiovisuelles Marketing und Computersysteme GmbH", "AVM GmbH"),
	newVendor("Amazon", "Amazon Technologies Inc."),
	newVendor("Apple", "Apple, Inc."),
	newVendor("Arduino", "ARDUINO AG"),
	newVendor("Arista", "Arista Networks", "Arista Networks, Inc."),
	newVendor("Bosch", "Robert Bosch GmbH"),
	newVendor("Broadcom", "Broadcom", "Broadcom Limited"),
	newVendor("Brother", "Brother Industries, LTD.", "Brother industries, LTD."),
	newVendor("Canon", "CANON INC."),
	newVendor("Cisco", "Cisco Systems, Inc", "Cisco Meraki"),
	newVendor("Commscope", "Commscope"),
	newVendor("D-Link", "D-Link International", "D-Link Corporation"),
	newVendor("DJI", "DJI BAIWANG TECHNOLOGY CO LTD"),
	newVendor("Dell", "Dell Inc."),
	newVendor("Epson", "Seiko Epson Corporation"),
	newVendor("Ericsson", "Ericsson AB", "Ericsson"),
	newVendor("Espressif", "Espressif Inc."),
	newVendor("Extreme Networks", "Extreme Networks, Inc."),
	newVendor("Fitbit", "Fitbit, Inc."),
	newVendor("Fortinet", "Fortinet, Inc."),
	newVendor("Fujitsu", "FUJITSU LIMITED"),
	newVendor("Garmin", "Garmin International"),
	newVendor("Gigabyte", "GIGA-BYTE TECHNOLOGY CO.,LTD."),
	newVendor("Google", "Google, Inc."),
	newVendor("GoPro", "GoPro"),
	newVendor("H3C", "New H3C Technologies Co., Ltd"),
	newVendor("HP", "Hewlett Packard", "HP Inc."),
	newVendor("HPE", "Hewlett Packard Enterprise"),
	newVendor("Hikvision", "Hangzhou Hikvision Digital Technology Co.,Ltd."),
	newVendor("Hisense", "HISENSE VISUAL TECHNOLOGY CO.,LTD"),
	newVendor("Hitachi", "Hitachi, Ltd."),
	newVendor("Honeywell", "Honeywell"),
	newVendor("Huawei", "HUAWEI TECHNOLOGIES CO.,LTD", "Huawei Device Co., Ltd."),
	newVendor("IBM", "IBM Corp", "IBM"),
	newVendor("Intel", "Intel Corporate", "Intel Corporation"),
	newVendor("Juniper", "Juniper Networks"),
	newVendor("Konica Minolta", "KONICA MINOLTA HOLDINGS, INC."),
	newVendor("Kyocera", "KYOCERA CORPORATION", "KYOCERA Corporation"),
	newVendor("LG", "LG Electronics (Mobile Communications)", "LG Electronics"),
	newVendor("Lenovo", "Lenovo Mobile Communication Technology Ltd.", "Lenovo"),
	newVendor("Linksys", "Cisco-Linksys, LLC"),
	newVendor("Logitech", "Logitech", "Logitech, Inc"),
	newVendor("MSI", "Micro-Star INTL CO., LTD."),
	newVendor("Marvell", "Marvell Semiconductors"),
	newVendor("MediaTek", "MediaTek Inc"),
	newVendor("Mellanox", "Mellanox Technologies, Inc."),
	newVendor("Meta", "Meta Platforms, Inc."),
	newVendor("Microsoft", "Microsoft Corporation"),
	newVendor("MikroTik", "Routerboard.com"),
	newVendor("Motorola", "Motorola Mobility LLC, a Lenovo Company"),
	newVendor("NEC", "NEC Platforms, Ltd.", "NEC Corporation"),
	newVendor("NETGEAR", "NETGEAR"),
	newVendor("NVIDIA", "NVIDIA Corporation"),
	newVendor("NXP", "NXP Semiconductors", "NXP Semiconductor (Tianjin) LTD."),
	newVendor("Nintendo", "Nintendo Co.,Ltd", "Nintendo Co., Ltd."),
	newVendor("Nokia", "Nokia", "Nokia Corporation"),
	newVendor("Nordic Semiconductor", "Nordic Semiconductor ASA"),
	newVendor("OPPO", "GUANGDONG OPPO MOBILE TELECOMMUNICATIONS CORP.,LTD"),
	newVendor("Oracle", "Oracle Corporation"),
	newVendor("Palo Alto Networks", "Palo Alto Networks"),
	newVendor("Panasonic", "Panasonic Corporation AVC Networks Company"),
	newVendor("Philips", "Philips"),
	newVendor("QNAP", "QNAP Systems, Inc."),
	newVendor("Qualcomm", "Qualcomm Inc."),
	newVendor("Raspberry Pi", "Raspberry Pi Trading Ltd", "Raspberry Pi (Trading) Ltd", "Raspberry Pi Foundation"),
	newVendor("Realtek", "REALTEK SEMICONDUCTOR CORP."),
	newVendor("Rockwell Automation", "Rockwell Automation"),
	newVendor("Roku", "Roku, Inc.", "Roku, Inc"),
	newVendor("Ruckus", "Ruckus Wireless"),
	newVendor("STMicroelectronics", "STMicroelectronics International NV", "STMicrolectronics International NV"),
	newVendor("Sagemcom", "Sagemcom Broadband SAS"),
	newVendor("Samsung", "Samsung Electronics Co.,Ltd"),
	newVendor("Schneider Electric", "Schneider Electric"),
	newVendor("Sharp", "SHARP Corporation"),
	newVendor("Siemens", "Siemens AG", "SIEMENS AG"),
	newVendor("Silicon Labs", "Silicon Laboratories"),
	newVendor("Sonos", "Sonos, Inc."),
	newVendor("Sony", "Sony Corporation", "Sony Interactive Entertainment Inc."),
	newVendor("Super Micro", "Super Micro Computer, Inc."),
	newVendor("Synology", "Synology Incorporated"),
	newVendor("TCL", "TCL King Electrical Appliances(Huizhou)Co.,Ltd"),
	newVendor("TP-Link", "TP-LINK TECHNOLOGIES CO.,LTD.", "TP-Link Systems Inc.", "TP-Link Systems Inc"),
	newVendor("Tesla", "Tesla,Inc."),
	newVendor("Texas Instruments", "Texas Instruments"),
	newVendor("Toshiba", "Toshiba"),
	newVendor("Ubiquiti", "Ubiquiti Inc"),
	newVendor("VMware", "VMware, Inc."),
	newVendor("Vizio", "Vizio, Inc"),
	newVendor("Xerox", "XEROX CORPORATION", "Xerox Corporation"),
	newVendor("Xiaomi", "Xiaomi Communications Co Ltd"),
	newVendor("ZTE", "zte corporation"),
	newVendor("Zebra", "Zebra Technologies Inc.", "Zebra Technologies Inc"),
	newVendor("eero", "eero inc."),
	newVendor("vivo", "vivo Mobile Communication Co., Ltd."),
}

const ouiSize = 3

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

func run(output, url string, perVendor int) error {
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
	records, err := readResponse(url, resp)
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

func readResponse(url string, resp *http.Response) (rows [][2]string, err error) {
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			rows = nil
			err = errors.Join(err, closeErr)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	return readRegistry(resp.Body)
}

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

func selectOUIs(rows [][2]string, vendors []vendor, perVendor int) ([]entry, error) {
	if perVendor < 1 {
		return nil, errors.New("per-vendor must be positive")
	}
	owners := make(map[string]int, len(vendors))
	for i, vend := range vendors {
		for _, org := range vend.organizations {
			if _, exists := owners[org]; exists {
				return nil, fmt.Errorf("duplicate organization %q", org)
			}
			owners[org] = i
		}
	}
	byVendor := make([][]entry, len(vendors))
	for _, row := range rows {
		i, ok := owners[row[1]]
		if !ok {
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
			byVendor[i] = append(byVendor[i], entry{oui: oui, vendor: vendors[i].name, org: row[1]})
		}
	}
	entries := make([]entry, 0, len(vendors))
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

type tableRow struct {
	elements [ouiSize]ast.Expr
	list     [1]*ast.Comment
	octets   [ouiSize]ast.BasicLit
	note     ast.Comment
	group    ast.CommentGroup
	literal  ast.CompositeLit
}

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

	var buf bytes.Buffer
	buf.Grow(int(table.End()-base) + len(entries) + 64)
	if err := writeTable(&buf, fset, file, lines); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeTable(w io.Writer, fset *token.FileSet, file *ast.File, lines []int) error {
	for i, group := range file.Comments {
		text := group.List[0].Text
		if !utf8.ValidString(text) || strings.ContainsAny(text, "\r\n\x00\uFEFF") {
			return fmt.Errorf("invalid text in generated comment %d", i+1)
		}
	}
	size := int(file.End()) - fset.Base()
	if !fset.AddFile("oui_table.go", -1, size).SetLines(lines) {
		return errors.New("invalid generated line offsets")
	}
	return format.Node(w, fset, file)
}
