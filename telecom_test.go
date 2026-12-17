package randomizer_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/colduction/randomizer-go"
)

var benchTelecom []byte

func luhnValid(s string) bool {
	sum := 0
	double := false
	for i := len(s) - 1; i >= 0; i-- {
		v := int(s[i] - '0')
		if double {
			v *= 2
			if v > 9 {
				v -= 9
			}
		}
		sum += v
		double = !double
	}
	return sum%10 == 0
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func TestTelecomLuhnVector(t *testing.T) {
	got := randomizer.Telecom.String(randomizer.IMEI, randomizer.TelecomOptions{TAC: "49015420"})
	if len(got) != 15 || !strings.HasPrefix(got, "49015420") || !luhnValid(got) {
		t.Fatalf("IMEI with TAC = %q, want 15 Luhn-valid digits", got)
	}
	g := randomizer.New(fixedProvider(323751))
	if got := g.Telecom.String(randomizer.IMEI, randomizer.TelecomOptions{TAC: "49015420"}); got != "490154203237518" || !luhnValid(got) {
		t.Fatalf("GSMA sample = %q, want 490154203237518", got)
	}
}

func TestTelecomDigitPairs(t *testing.T) {
	for pair := range 100 {
		g := randomizer.New(fixedProvider(pair * 10101))
		out := g.Telecom.String(randomizer.IMEISV, randomizer.TelecomOptions{Test: true, SVN: "98"})
		want := "00" + strings.Repeat(fmt.Sprintf("%02d", pair), 6) + "98"
		if out != want {
			t.Fatalf("pair %02d produced %q, want %q", pair, out, want)
		}
		imei := g.Telecom.String(randomizer.IMEI, randomizer.TelecomOptions{Test: true})
		if len(imei) != 15 || imei[:14] != want[:14] || !luhnValid(imei) {
			t.Fatalf("pair %02d produced invalid IMEI %q", pair, imei)
		}
		serial := strings.Repeat(fmt.Sprintf("%02d", pair), 8)
		source := randomizer.New(fixedProvider(uint64(pair) * 101010101010101))
		for length := 18; length <= 20; length++ {
			for size := 3; size <= 7; size++ {
				iin := "8999999"[:size]
				options := randomizer.TelecomOptions{IIN: iin, Length: length}
				got := source.Telecom.String(randomizer.ICCID, options)
				digits := length - size - 1
				if len(got) != length || got[:length-1] != iin+serial[len(serial)-digits:] || !luhnValid(got) {
					t.Fatalf("ICCID(%+v, pair %02d) = %q", options, pair, got)
				}
			}
		}
	}
}

func TestTelecomIMEISourceConsumption(t *testing.T) {
	source := newSeqProvider(t, 0, ^uint64(0), 123, 456789)
	g := randomizer.New(source)
	got := g.Telecom.String(randomizer.IMEI, randomizer.TelecomOptions{})
	if len(got) != 15 || got[:14] != "98000123456789" || !luhnValid(got) || source.i != 4 {
		t.Fatalf("IMEI = %q after %d draws", got, source.i)
	}
}

func TestTelecomICCIDWidths(t *testing.T) {
	const limit = 18_000_000_000_000_000_000
	for length := 18; length <= 20; length++ {
		for size := 3; size <= 7; size++ {
			iin := "8912345"[:size]
			options := randomizer.TelecomOptions{IIN: iin, Length: length}
			for _, x := range []uint64{0, 1234567890123456, limit - 1} {
				g := randomizer.New(newSeqProvider(t, limit, ^uint64(0), x))
				var buf [24]byte
				copy(buf[:], "id:")
				buf[length+3] = 0xa5
				out := g.Telecom.Append(buf[:3], randomizer.ICCID, options)
				wantDigits := fmt.Sprintf("%020d", x)[20-(length-size-1):]
				if len(out) != length+3 || &out[0] != &buf[0] || buf[length+3] != 0xa5 || string(out[:len(out)-1]) != "id:"+iin+wantDigits || !luhnValid(string(out[3:])) {
					t.Fatalf("ICCID(%+v, %d) = %q", options, x, out)
				}
			}
		}
	}
}

func TestTelecomIMEI(t *testing.T) {
	for range 1000 {
		imei := randomizer.Telecom.String(randomizer.IMEI, randomizer.TelecomOptions{})
		if len(imei) != 15 || !allDigits(imei) || !luhnValid(imei) {
			t.Fatalf("IMEI = %q, want 15 Luhn-valid digits", imei)
		}
		if rbi := imei[:2]; rbi == "00" || rbi == "99" || rbi[0] == '0' && rbi[1] != '1' {
			t.Fatalf("IMEI = %q uses test or reserved Reporting Body Identifier", imei)
		}
		test := randomizer.Telecom.String(randomizer.IMEI, randomizer.TelecomOptions{Test: true})
		if len(test) != 15 || !strings.HasPrefix(test, "00") || !luhnValid(test) {
			t.Fatalf("IMEI test = %q, want 00 range", test)
		}
	}
}

func TestTelecomIMEISV(t *testing.T) {
	for range 1000 {
		sv := randomizer.Telecom.String(randomizer.IMEISV, randomizer.TelecomOptions{})
		if len(sv) != 16 || !allDigits(sv) || sv[14:] == "99" {
			t.Fatalf("IMEISV = %q, want 16 digits with SVN other than 99", sv)
		}
	}
	got := randomizer.Telecom.String(randomizer.IMEISV, randomizer.TelecomOptions{TAC: "35123456", SVN: "07"})
	if len(got) != 16 || !strings.HasPrefix(got, "35123456") || !strings.HasSuffix(got, "07") {
		t.Fatalf("IMEISV with options = %q", got)
	}
	source := newSeqProvider(t, ^uint64(0), 123, 456789, 0, ^uint64(0))
	g := randomizer.New(source)
	if got := g.Telecom.String(randomizer.IMEISV, randomizer.TelecomOptions{}); got != "9800012345678998" || source.i != 5 {
		t.Fatalf("IMEISV = %q after %d draws", got, source.i)
	}
}

func TestTelecomICCID(t *testing.T) {
	for range 1000 {
		iccid := randomizer.Telecom.String(randomizer.ICCID, randomizer.TelecomOptions{})
		if len(iccid) != 19 || !strings.HasPrefix(iccid, "89") || !allDigits(iccid) || !luhnValid(iccid) {
			t.Fatalf("ICCID = %q, want 19 Luhn-valid digits starting with 89", iccid)
		}
	}
	for _, length := range []int{18, 19, 20} {
		got := randomizer.Telecom.String(randomizer.ICCID, randomizer.TelecomOptions{IIN: "8901", Length: length})
		if len(got) != length || !strings.HasPrefix(got, "8901") || !luhnValid(got) {
			t.Fatalf("ICCID(IIN 8901, %d) = %q", length, got)
		}
	}
}

func TestTelecomMEID(t *testing.T) {
	for range 1000 {
		meid := randomizer.Telecom.String(randomizer.MEID, randomizer.TelecomOptions{})
		if len(meid) != 14 || strings.ToUpper(meid) != meid {
			t.Fatalf("MEID = %q, want 14 uppercase hex digits", meid)
		}
		for i := 0; i < len(meid); i++ {
			if !strings.ContainsRune("0123456789ABCDEF", rune(meid[i])) {
				t.Fatalf("MEID = %q contains non-hex byte", meid)
			}
		}
		if meid[0] < 'A' {
			t.Fatalf("MEID = %q, want regional code in [A0, FF]", meid)
		}
	}
}

func TestTelecomInvalidOptions(t *testing.T) {
	cases := []struct {
		kind    randomizer.TelecomKind
		options randomizer.TelecomOptions
	}{
		{randomizer.IMEI, randomizer.TelecomOptions{TAC: "12"}},
		{randomizer.IMEI, randomizer.TelecomOptions{TAC: "1234567x"}},
		{randomizer.IMEISV, randomizer.TelecomOptions{TAC: "1234567x", SVN: "01"}},
		{randomizer.IMEISV, randomizer.TelecomOptions{SVN: "99"}},
		{randomizer.IMEISV, randomizer.TelecomOptions{SVN: "7"}},
		{randomizer.ICCID, randomizer.TelecomOptions{IIN: "1234"}},
		{randomizer.ICCID, randomizer.TelecomOptions{IIN: "89"}},
		{randomizer.ICCID, randomizer.TelecomOptions{Length: 17}},
		{randomizer.ICCID, randomizer.TelecomOptions{Length: 21}},
	}
	g := randomizer.New(newSeqProvider(t))
	for _, tc := range cases {
		if allocs := testing.AllocsPerRun(100, func() { benchTelecom = g.Telecom.Append(nil, tc.kind, tc.options) }); allocs != 0 {
			t.Fatalf("invalid options %+v allocate %v times", tc.options, allocs)
		}
		if got := g.Telecom.String(tc.kind, tc.options); got != "" {
			t.Fatalf("String(%d, %+v) = %q, want empty", tc.kind, tc.options, got)
		}
		dst := []byte("id:")
		if got := randomizer.Telecom.Append(dst, tc.kind, tc.options); string(got) != "id:" {
			t.Fatalf("Append(%d, %+v) = %q, want dst unchanged", tc.kind, tc.options, got)
		}
	}
}

func TestTelecomAppendAllocs(t *testing.T) {
	for _, kind := range []randomizer.TelecomKind{randomizer.IMEI, randomizer.IMEISV, randomizer.ICCID, randomizer.MEID} {
		if allocs := testing.AllocsPerRun(1000, func() {
			var buf [32]byte
			out := randomizer.Telecom.Append(buf[:0], kind, randomizer.TelecomOptions{})
			if len(out) == 0 {
				t.Fatal("empty identifier")
			}
		}); allocs != 0 {
			t.Fatalf("Append(%d) with caller buffer allocs/op = %v, want 0", kind, allocs)
		}
	}
}

func BenchmarkTelecomAppendIMEI(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchTelecom = randomizer.Telecom.Append(benchBuffer[:0], randomizer.IMEI, randomizer.TelecomOptions{})
	}
}

func BenchmarkTelecomStringICCID(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchWordString = randomizer.Telecom.String(randomizer.ICCID, randomizer.TelecomOptions{})
	}
}

func TestICCIDSourceConsumption(t *testing.T) {
	for length := 18; length <= 20; length++ {
		source := newSeqProvider(t, ^uint64(0), 123456789)
		g := randomizer.New(source)
		got := g.Telecom.String(randomizer.ICCID, randomizer.TelecomOptions{Length: length})
		if len(got) != length || !strings.HasPrefix(got, "89998") || !luhnValid(got) || source.i != 2 {
			t.Fatalf("length %d: %q after %d draws", length, got, source.i)
		}
	}
}

func BenchmarkTelecomAppendMEID(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchTelecom = randomizer.Telecom.Append(benchBuffer[:0], randomizer.MEID, randomizer.TelecomOptions{})
	}
}

func BenchmarkTelecomAppendIMEISV(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchTelecom = randomizer.Telecom.Append(benchBuffer[:0], randomizer.IMEISV, randomizer.TelecomOptions{})
	}
}
