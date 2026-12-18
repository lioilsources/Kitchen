package escpos

import "encoding/json"

// Settings are the parser options as the config has them (escpos.charset, table_re, …).
// Empty fields mean the defaults.
type Settings struct {
	Charset  string `json:"charset,omitempty"`
	TableRe  string `json:"table_re,omitempty"`
	ItemRe   string `json:"item_re,omitempty"`
	ModRe    string `json:"mod_re,omitempty"`
	CourseRe string `json:"course_re,omitempty"`
}

func (s Settings) Parser() (*Parser, error) {
	return NewParser(s.Charset, s.TableRe, s.ItemRe, s.ModRe, s.CourseRe)
}

// Sample is what the parser reads from one bon of a print job.
type Sample struct {
	OK     bool   `json:"ok"`               // a kitchen bon: it has a table and at least one item
	Raster bool   `json:"raster,omitempty"` // carries image data; with OK=false and no text it is a picture
	Table  string `json:"table,omitempty"`
	Lines  []Line `json:"lines,omitempty"`
	Raw    string `json:"-"` // text left after removing printer commands
}

// ParseJob splits one print job into bons and parses each of them.
func ParseJob(p *Parser, job []byte) []Sample {
	var out []Sample
	for _, bon := range Split(job) {
		t, ok := p.Parse(bon)
		out = append(out, Sample{OK: ok, Raster: t.Raster, Table: t.Table, Lines: t.Lines, Raw: t.Raw})
	}
	return out
}

// Golden is the expected result stored next to a captured sample: testdata/<name>.bin holds the raw
// print job, testdata/<name>.json this structure. TestSamples checks every pair.
type Golden struct {
	Settings Settings `json:"settings"`
	Bons     []Sample `json:"bons"`
}

// MarshalGolden renders the result of ParseJob as the content of testdata/<name>.json.
func MarshalGolden(set Settings, bons []Sample) ([]byte, error) {
	b, err := json.MarshalIndent(Golden{Settings: set, Bons: bons}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
