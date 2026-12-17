// Package filer is the filer UI of goda-fi.vim, as ddu-ui-filer: the items
// of trees in a buffer (goda-fi-filer-{name}, filetype "goda-fi-filer"),
// with the path of each source at the top (displayRoot), sorted.
//
// It is a UI of ui/ff (ff.NewUI): the params of ff with other defaults
// (splitDirection "aboveleft") and its own, the actions of ff, and its own
// buffer.
package filer

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Shougo/goda-fi-ui-ff.vim/ui/ff"
	"github.com/Shougo/goda-fi.vim/fi"
)

// Params are those of ff (ff.Params), and these, as ddu-ui-filer's.
type Params struct {
	ff.Params
	// DisplayRoot: a line of the path of each source before its items
	// ("file:~/work"), its root item.
	DisplayRoot *bool `json:"displayRoot"`
	// Sort: "filename", "natural", "extension", "size", "time" or "none";
	// upper case reverses it. The items of a tree are sorted among them.
	Sort string `json:"sort"`
	// SortTreesFirst: the trees before the other items.
	SortTreesFirst bool `json:"sortTreesFirst"`
	// FileFilter: a regexp (Go's) the words of the items that are not
	// trees must match.
	FileFilter string `json:"fileFilter"`
}

// DefaultParams are those of ddu-ui-filer.
func DefaultParams() Params {
	p := Params{Params: ff.DefaultParams()}
	p.SplitDirection = "aboveleft"
	p.DisplayRoot = new(true)
	p.Sort = "none"
	return p
}

// Decode gives the params: DefaultParams() and uiParams.
func Decode(uiParams any) (Params, error) { return decodeOver(DefaultParams(), uiParams) }

// fill gives p with its zero fields (nil for a pointer, a map or any) those
// of def, the fields of the embedded ff.Params one by one.
func fill(p, def Params) Params {
	fillValue(reflect.ValueOf(&p).Elem(), reflect.ValueOf(def))
	return p
}

func fillValue(p, def reflect.Value) {
	for i := range p.NumField() {
		f := p.Field(i)
		if !f.CanSet() {
			continue
		}
		if p.Type().Field(i).Anonymous && f.Kind() == reflect.Struct {
			fillValue(f, def.Field(i))
		} else if f.IsZero() {
			f.Set(def.Field(i))
		}
	}
}

// decodeOver gives base with uiParams over it, base left as it is (its maps
// are not shared by the sessions).
func decodeOver(base Params, uiParams any) (Params, error) {
	b, err := json.Marshal(base)
	if err != nil {
		return base, err
	}
	var p Params
	if err := json.Unmarshal(b, &p); err != nil {
		return base, err
	}
	if err := fi.Decode(uiParams, &p); err != nil {
		return p, err
	}
	return p, nil
}

// New returns the UI "filer" with p, to add to the builder: p are its
// params in the binary, over DefaultParams (the zero fields of p are the
// defaults), and the uiParams of the options go over them.
func New(p Params) *ff.UI {
	base := fill(p, DefaultParams())
	return ff.NewUI(ff.Options{
		Name: "filer",
		Params: func(uiParams any) (ff.Params, error) {
			p, err := decodeOver(base, uiParams)
			return p.Params, err
		},
		Items: func(v *fi.View) ([]fi.Item, error) {
			p, err := decodeOver(base, v.UIParams)
			if err != nil {
				return nil, err
			}
			return items(v, p)
		},
		Vars: vars,
	})
}

// vars: b:goda_fi_ui_filer_path and t:goda_fi_ui_filer_path, as
// ddu-ui-filer's b:ddu_ui_filer_path and t:ddu_ui_filer_path: the path of
// the first source.
func vars(v *fi.View) map[string]any {
	if len(v.Roots) == 0 || v.Roots[0].Word == "" {
		return nil
	}
	return map[string]any{"goda_fi_ui_filer_path": v.Roots[0].Word}
}

// items are the lines of the filer: for each source, its root item
// (displayRoot) and its items, those that are not trees matching
// fileFilter, sorted (sort, sortTreesFirst) among those of the same tree.
func items(v *fi.View, p Params) ([]fi.Item, error) {
	var re *regexp.Regexp
	if p.FileFilter != "" {
		var err error
		if re, err = regexp.Compile(p.FileFilter); err != nil {
			return nil, err
		}
	}
	bySource := map[int][]fi.Item{}
	for _, it := range v.Items {
		if re != nil && !it.IsTree && !re.MatchString(it.Word) {
			continue
		}
		bySource[it.SourceIndex()] = append(bySource[it.SourceIndex()], it)
	}
	less := sortFunc(p.Sort)
	var out []fi.Item
	for i := range v.Sources {
		if p.DisplayRoot != nil && *p.DisplayRoot && i < len(v.Roots) {
			out = append(out, rootLine(v.Roots[i], p))
		}
		out = append(out, sortTree(bySource[i], treeLevel, less, p.SortTreesFirst)...)
	}
	return out, nil
}

// rootLine is the root item as shown: "{source}:{path}", "~" for the home
// directory.
func rootLine(root fi.Item, p Params) fi.Item {
	path := root.Word
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if path == home {
			path = "~"
		} else if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
			path = "~/" + filepath.ToSlash(rest)
		}
	}
	name := root.SourceName()
	root.Display = name + ":" + path
	root.Highlights = []fi.Highlight{
		{Name: "root-source-name", HlGroup: or(p.Highlights["sourceName"], "Type"), Col: 1, Width: len(name)},
		{Name: "root-source-path", HlGroup: or(p.Highlights["sourcePath"], "String"), Col: len(name) + 2, Width: len(path)},
	}
	return root
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// sortTree sorts the items of each tree among them, keeping the items of a
// tree under it.
func treeLevel(it *fi.Item) int { return it.TreeLevel() }

func sortTree(items []fi.Item, level func(*fi.Item) int, less func(a, b *fi.Item) int, treesFirst bool) []fi.Item {
	if (less == nil && !treesFirst) || len(items) < 2 {
		return items
	}
	type block struct{ items []fi.Item }
	// The blocks of the items of the first level: an item and those under
	// it.
	var blocks []block
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && level(&items[j]) > level(&items[i]) {
			j++
		}
		blocks = append(blocks, block{items[i:j]})
		i = j
	}
	slices.SortStableFunc(blocks, func(a, b block) int {
		x, y := &a.items[0], &b.items[0]
		if treesFirst && x.IsTree != y.IsTree {
			if x.IsTree {
				return -1
			}
			return 1
		}
		if less == nil {
			return 0
		}
		return less(x, y)
	})
	out := make([]fi.Item, 0, len(items))
	for _, b := range blocks {
		out = append(out, b.items[0])
		out = append(out, sortTree(b.items[1:], level, less, treesFirst)...)
	}
	return out
}

func pathOf(it *fi.Item) string {
	if it.TreePath != "" {
		return it.TreePath
	}
	return it.Word
}

func nameOf(it *fi.Item) string { return filepath.Base(strings.TrimRight(pathOf(it), `/\`)) }

// sortFunc is the comparison of the sort param (nil: none).
func sortFunc(method string) func(a, b *fi.Item) int {
	var f func(a, b *fi.Item) int
	switch strings.ToLower(method) {
	case "filename":
		f = func(a, b *fi.Item) int { return strings.Compare(pathOf(a), pathOf(b)) }
	case "natural":
		f = func(a, b *fi.Item) int { return naturalCompare(nameOf(a), nameOf(b)) }
	case "extension":
		f = func(a, b *fi.Item) int { return strings.Compare(filepath.Ext(nameOf(a)), filepath.Ext(nameOf(b))) }
	case "size":
		f = func(a, b *fi.Item) int { return cmp.Compare(size(a), size(b)) }
	case "time":
		f = func(a, b *fi.Item) int { return cmp.Compare(mtime(a), mtime(b)) }
	default:
		return nil
	}
	if strings.ToLower(method) != method {
		return func(a, b *fi.Item) int { return f(b, a) }
	}
	return f
}

func size(it *fi.Item) int64 {
	if it.Status == nil {
		return -1
	}
	return it.Status.Size
}

func mtime(it *fi.Item) int64 {
	if it.Status == nil {
		return -1
	}
	return it.Status.Time
}

// naturalCompare compares names case insensitively, numbers by their
// value ("file2" before "file10"). A number is a run of the digits of one
// kind: "１２" (fullwidth) is not "12", and comes after the numbers of ASCII
// digits.
func naturalCompare(a, b string) int {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		// A number is compared to another rune as the zero of its digits.
		za, zb := digitZero(ra[i]), digitZero(rb[j])
		if za < 0 || za != zb {
			if c := cmp.Compare(sortKey(ra[i], za), sortKey(rb[j], zb)); c != 0 {
				return c
			}
			i++
			j++
			continue
		}
		si := i
		for i < len(ra) && digitZero(ra[i]) == za {
			i++
		}
		sj := j
		for j < len(rb) && digitZero(rb[j]) == zb {
			j++
		}
		na := trimZeros(ra[si:i], za)
		nb := trimZeros(rb[sj:j], zb)
		if c := cmp.Compare(len(na), len(nb)); c != 0 {
			return c
		}
		if c := slices.Compare(na, nb); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(ra)-i, len(rb)-j)
}

// digitZero is the zero of the digits of r ('0' for '7', '０' for '７'), -1
// if r is no digit. The digits of Unicode are in runs of ten from zero to
// nine.
func digitZero(r rune) rune {
	if r < utf8.RuneSelf {
		if '0' <= r && r <= '9' {
			return '0'
		}
		return -1
	}
	if !unicode.IsDigit(r) {
		return -1
	}
	for _, rg := range unicode.Nd.R16 {
		if lo := rune(rg.Lo); lo <= r && r <= rune(rg.Hi) {
			return r - (r-lo)%10
		}
	}
	for _, rg := range unicode.Nd.R32 {
		if lo := rune(rg.Lo); lo <= r && r <= rune(rg.Hi) {
			return r - (r-lo)%10
		}
	}
	return -1
}

// sortKey is r, or the zero of its digits.
func sortKey(r, zero rune) rune {
	if zero >= 0 {
		return zero
	}
	return r
}

// trimZeros is the digits without their leading zeros.
func trimZeros(digits []rune, zero rune) []rune {
	for len(digits) > 0 && digits[0] == zero {
		digits = digits[1:]
	}
	return digits
}
