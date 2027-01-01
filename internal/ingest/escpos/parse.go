// Package escpos sits between any POS and its kitchen printer (TCP 9100), forwards the bytes unchanged
// and parses each bon (table, items, mods) into an order. Works with any POS without an API.
package escpos

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
)

const (
	esc = 0x1B
	gs  = 0x1D
	fs  = 0x1C
	dle = 0x10
)

// Ticket is one parsed bon.
type Ticket struct {
	Table string
	Lines []Line
	Raw   string // text after stripping control codes (pro ladění parseru)
	// Raster: the bon carries image data (GS v 0, GS ( L, GS 8 L, ESC *). A logo is harmless;
	// a POS that prints the whole bon as a picture leaves no text to parse — see ImageOnly.
	Raster bool
	// Key and PrintedAt are set for bons that come from a spooled print job (predavka-relay): the job id plus
	// the bon's position in the job, and when the relay captured it. Empty for bons read off the wire.
	Key       string    `json:"-"`
	PrintedAt time.Time `json:"-"`
}

// ImageOnly reports a bon printed as a picture: image data and no readable text.
// The parser cannot read it; the bytes still reach the printer unchanged.
func (t Ticket) ImageOnly() bool {
	if !t.Raster {
		return false
	}
	for _, r := range t.Raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

type Line struct {
	Qty    int      `json:"qty"`
	Name   string   `json:"name"`
	Mods   []string `json:"mods,omitempty"`
	Course int      `json:"course,omitempty"`
}

type Parser struct {
	charset  string
	tableRe  *regexp.Regexp
	itemRe   *regexp.Regexp
	modRe    *regexp.Regexp
	courseRe *regexp.Regexp
	priceRe  *regexp.Regexp
	ignoreRe *regexp.Regexp
}

const (
	DefaultTableRe  = `(?i)\b(?:st[ůu]l|table|stul)\s*(?:č\.|c\.|#|:)?\s*(?P<table>[0-9A-Za-z/-]+)`
	DefaultItemRe   = `^\s*(?P<qty>\d{1,3})\s*(?:x|×|ks|\*)?\s+(?P<name>\S.*?)\s*$`
	DefaultModRe    = `^\s*(?:[-+*>]|\.\.)\s*(?P<mod>\S.*?)\s*$`
	DefaultCourseRe = `(?i)^\W*(?:(?P<course>\d)\.?\s*chod|chod\s*(?P<course2>\d)|course\s*(?P<course3>\d))\W*$`
)

func NewParser(charset, tableRe, itemRe, modRe, courseRe string) (*Parser, error) {
	or := func(s, d string) string {
		if s == "" {
			return d
		}
		return s
	}
	p := &Parser{charset: or(charset, "cp852")}
	var err error
	for _, c := range []struct {
		dst **regexp.Regexp
		src string
	}{
		{&p.tableRe, or(tableRe, DefaultTableRe)},
		{&p.itemRe, or(itemRe, DefaultItemRe)},
		{&p.modRe, or(modRe, DefaultModRe)},
		{&p.courseRe, or(courseRe, DefaultCourseRe)},
	} {
		if *c.dst, err = regexp.Compile(c.src); err != nil {
			return nil, fmt.Errorf("escpos regex %q: %w", c.src, err)
		}
	}
	p.priceRe = regexp.MustCompile(`\s+\d+(?:[ .]\d{3})*[,.]\d{2}\s*(?:Kč|Kc|CZK|,-)?\s*$`)
	p.ignoreRe = regexp.MustCompile(`(?i)^\s*(?:celkem|suma|účet|ucet|číšník|cisnik|obsluha|datum|čas|cas|bon|objednávka|objednavka|tel|ič|dič|děkujeme|dekujeme)\b|^[\s=\-_*#.]+$`)
	return p, nil
}

// Token kinds of the printer command stream.
const (
	tokByte  = iota // one byte of text (printable, \n or \t)
	tokSkip         // control sequence the parser does not care about
	tokCut          // GS V: paper cut, the end of a bon
	tokImage        // image data: GS v 0, GS ( L, GS 8 L, ESC *
	tokPage         // ESC t n: code page switch
)

// next reads the token at raw[i] and returns its length (at least 1, never past the end).
// Lengths matter: image data is arbitrary bytes, and reading them as commands or text would
// invent cuts and item lines.
func next(raw []byte, i int) (n, tok int) {
	rest := len(raw) - i
	clamp := func(n int) int {
		if n < 1 || n > rest {
			return rest
		}
		return n
	}
	switch c := raw[i]; c {
	case esc:
		if rest < 2 {
			return rest, tokSkip
		}
		switch raw[i+1] {
		case '@', '2', '<': // init, default spacing
			return 2, tokSkip
		case 'p': // cash drawer: m t1 t2
			return clamp(5), tokSkip
		case 't':
			return clamp(3), tokPage
		case '*': // bit image: m nL nH data
			if rest < 5 {
				return rest, tokImage
			}
			w := int(raw[i+3]) | int(raw[i+4])<<8
			if raw[i+2] >= 32 {
				w *= 3
			}
			return clamp(5 + w), tokImage
		default: // většina ESC příkazů má 1 parametr (ESC ! E - a d J M G R 3 a …)
			return clamp(3), tokSkip
		}
	case gs:
		if rest < 2 {
			return rest, tokSkip
		}
		switch raw[i+1] {
		case 'V':
			if rest >= 3 && (raw[i+2] == 65 || raw[i+2] == 66) {
				return clamp(4), tokCut // GS V m n
			}
			return clamp(3), tokCut
		case 'k': // barcode
			if rest >= 3 && raw[i+2] <= 6 {
				j := bytes.IndexByte(raw[i+3:], 0)
				if j < 0 {
					return rest, tokSkip
				}
				return clamp(4 + j), tokSkip
			}
			if rest >= 4 {
				return clamp(4 + int(raw[i+3])), tokSkip
			}
			return rest, tokSkip
		case 'v': // raster: GS v 0 m xL xH yL yH data
			if rest < 8 {
				return rest, tokImage
			}
			x := int(raw[i+4]) | int(raw[i+5])<<8
			y := int(raw[i+6]) | int(raw[i+7])<<8
			return clamp(8 + x*y), tokImage
		case '(': // GS ( fn pL pH data; fn L = graphics
			tok = tokSkip
			if rest >= 3 && raw[i+2] == 'L' {
				tok = tokImage
			}
			if rest < 5 {
				return rest, tok
			}
			return clamp(5 + (int(raw[i+3]) | int(raw[i+4])<<8)), tok
		case '8': // GS 8 L p1 p2 p3 p4 data: graphics with a 32-bit length
			if rest >= 7 && raw[i+2] == 'L' {
				n := int(raw[i+3]) | int(raw[i+4])<<8 | int(raw[i+5])<<16 | int(raw[i+6])<<24
				return clamp(7 + n), tokImage
			}
			return clamp(3), tokSkip
		default: // GS ! B h w H f L … — 1 parametr
			return clamp(3), tokSkip
		}
	case fs:
		if rest >= 2 && (raw[i+1] == '&' || raw[i+1] == '.') {
			return 2, tokSkip
		}
		return clamp(3), tokSkip
	case dle: // DLE EOT n / DLE ENQ n — dotaz na stav
		return clamp(3), tokSkip
	case '\n', '\t':
		return 1, tokByte
	default:
		if c >= 0x20 {
			return 1, tokByte
		}
		return 1, tokSkip // \r and other control bytes
	}
}

// Split cuts a raw printer stream into bons at paper-cut commands (GS V).
func Split(raw []byte) [][]byte {
	var out [][]byte
	start := 0
	for i := 0; i < len(raw); {
		n, tok := next(raw, i)
		i += n
		if tok == tokCut {
			out = append(out, raw[start:i])
			start = i
		}
	}
	if start < len(raw) && len(bytes.TrimSpace(raw[start:])) > 0 {
		out = append(out, raw[start:])
	}
	return out
}

// Text strips ESC/POS control sequences and decodes the code page.
// ESC t n (výběr kódové stránky) přepíše nastavený charset: 18 → CP852, 45/47 → CP1250, 16 → CP1252.
func (p *Parser) Text(raw []byte) string {
	text, _ := p.scan(raw)
	return text
}

// scan walks the command stream once: it returns the decoded text and whether image data was seen.
func (p *Parser) scan(raw []byte) (text string, raster bool) {
	var b []byte
	cs := p.charset
	for i := 0; i < len(raw); {
		n, tok := next(raw, i)
		switch tok {
		case tokByte:
			b = append(b, raw[i])
		case tokImage:
			raster = true
		case tokPage:
			if n >= 3 {
				switch raw[i+2] {
				case 18:
					cs = "cp852"
				case 45, 47:
					cs = "cp1250"
				case 16:
					cs = "cp1252"
				}
			}
		}
		i += n
	}
	return decode(b, cs), raster
}

func decode(b []byte, cs string) string {
	var enc encoding.Encoding
	switch strings.ToLower(cs) {
	case "cp852", "pc852", "ibm852":
		enc = charmap.CodePage852
	case "cp1250", "windows-1250", "wpc1250":
		enc = charmap.Windows1250
	case "cp1252", "windows-1252":
		enc = charmap.Windows1252
	default:
		return string(b) // utf8
	}
	s, err := enc.NewDecoder().Bytes(b)
	if err != nil {
		return string(b)
	}
	return string(s)
}

// Parse turns one bon into a ticket. Returns ok=false when it does not look like a kitchen bon.
func (p *Parser) Parse(raw []byte) (Ticket, bool) {
	text, raster := p.scan(raw)
	t := Ticket{Raw: text, Raster: raster}
	course := 0
	for _, ln := range strings.Split(text, "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if t.Table == "" {
			if m := p.tableRe.FindStringSubmatch(ln); m != nil {
				t.Table = group(p.tableRe, m, "table")
				continue
			}
		}
		if m := p.courseRe.FindStringSubmatch(ln); m != nil {
			for _, g := range []string{"course", "course2", "course3"} {
				if v := group(p.courseRe, m, g); v != "" {
					course, _ = strconv.Atoi(v)
				}
			}
			continue
		}
		if p.ignoreRe.MatchString(ln) {
			continue
		}
		if m := p.itemRe.FindStringSubmatch(ln); m != nil {
			qty, _ := strconv.Atoi(group(p.itemRe, m, "qty"))
			name := strings.TrimSpace(p.priceRe.ReplaceAllString(group(p.itemRe, m, "name"), ""))
			if qty > 0 && name != "" {
				t.Lines = append(t.Lines, Line{Qty: qty, Name: name, Course: course})
			}
			continue
		}
		if m := p.modRe.FindStringSubmatch(ln); m != nil && len(t.Lines) > 0 {
			last := &t.Lines[len(t.Lines)-1]
			last.Mods = append(last.Mods, group(p.modRe, m, "mod"))
		}
	}
	return t, t.Table != "" && len(t.Lines) > 0
}

func group(re *regexp.Regexp, m []string, name string) string {
	if i := re.SubexpIndex(name); i >= 0 && i < len(m) {
		return m[i]
	}
	return ""
}
