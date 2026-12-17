package filer

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Shougo/goda-fi.vim/fi"
	"go.ymotongpoo.com/pbt"
)

// digitZeros are the zeros of the kinds of digits: ASCII, fullwidth,
// Arabic-Indic and mathematical double-struck (in a run of five kinds).
var digitZeros = []rune{'0', '０', '٠', '𝟘'}

// inDigits writes the ASCII digits of s as those of the zero ("12" -> "１２").
func inDigits(s string, zero rune) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r - '0' + zero
		}
		return r
	}, s)
}

// numberGen is the digits of a number of up to 4 digits, with 0 to 2
// leading zeros, of a kind of digitZeros, or ASCII only.
func numberGen(asciiOnly bool) pbt.Gen[string] {
	return pbt.Map(pbt.SliceOfN(pbt.IntRange(0, 9999), 3, 3), func(v []int) string {
		s := strings.Repeat("0", v[1]%3) + strconv.Itoa(v[0])
		if asciiOnly {
			return s
		}
		return inDigits(s, digitZeros[v[2]%len(digitZeros)])
	})
}

// wordGen is ASCII letters of both cases and some punctuation, no digits.
func wordGen() pbt.Gen[string] {
	return pbt.StringOfN(pbt.SampledFrom([]rune("aAbBzZ._-")), 1, 3)
}

// nameGen is a file name of words and numbers in any order; asciiOnly
// keeps the digits ASCII.
func nameGen(asciiOnly bool) pbt.Gen[string] {
	return pbt.Map(pbt.SliceOfN(pbt.OneOf(wordGen(), numberGen(asciiOnly)), 0, 4), func(parts []string) string {
		return strings.Join(parts, "")
	})
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// naturalCompare is an order: a name equals itself, a and b compare the
// other way round as b and a, and a <= b <= c is a <= c, for the names of
// ASCII letters of both cases, numbers with leading zeros and the numbers of
// other digits (fullwidth and more).
func TestPBTNaturalCompareOrder(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		names := pbt.SliceOfN(nameGen(false), 3, 3).Draw(t, "names")
		for _, a := range names {
			if c := naturalCompare(a, a); c != 0 {
				t.Fatalf("naturalCompare(%q, %q) = %d", a, a, c)
			}
		}
		for _, p := range [][2]int{{0, 1}, {1, 2}, {0, 2}} {
			a, b := names[p[0]], names[p[1]]
			if ab, ba := naturalCompare(a, b), naturalCompare(b, a); sign(ab) != -sign(ba) {
				t.Fatalf("naturalCompare(%q, %q) = %d, naturalCompare(%q, %q) = %d", a, b, ab, b, a, ba)
			}
		}
		// Each order of the three.
		for _, o := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			a, b, c := names[o[0]], names[o[1]], names[o[2]]
			if naturalCompare(a, b) <= 0 && naturalCompare(b, c) <= 0 && naturalCompare(a, c) > 0 {
				t.Fatalf("%q <= %q <= %q, but naturalCompare(%q, %q) = %d", a, b, c, a, c, naturalCompare(a, c))
			}
		}
	}, pbt.Checks(5000))
}

// The names that differ only by a number of one kind of digits (ASCII,
// fullwidth, ...) are in the order of the values of the numbers, with
// leading zeros or not. Those of two kinds are in the order of the zeros of
// the kinds, whatever the values.
func TestPBTNaturalCompareNumbers(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		prefix := pbt.StringOfN(pbt.SampledFrom([]rune("aAbB._-")), 0, 3).Draw(t, "prefix")
		suffix := pbt.StringOfN(pbt.SampledFrom([]rune("aAbB._-")), 0, 3).Draw(t, "suffix")
		v := pbt.SliceOfN(pbt.IntRange(0, 9999), 2, 2).Draw(t, "values")
		zeros := pbt.SliceOfN(pbt.SampledFrom(digitZeros), 2, 2).Draw(t, "zeros")
		if pbt.Bool().Draw(t, "sameKind") {
			zeros[1] = zeros[0]
		}
		if v[0] == v[1] && zeros[0] == zeros[1] {
			return
		}
		// Each number with 0 to 2 leading zeros.
		digits := func(value int, zero rune, label string) string {
			s := strings.Repeat("0", pbt.IntRange(0, 2).Draw(t, label+"Zeros")) + strconv.Itoa(value)
			return inDigits(s, zero)
		}
		a := prefix + digits(v[0], zeros[0], "a") + suffix
		b := prefix + digits(v[1], zeros[1], "b") + suffix
		want := sign(v[0] - v[1])
		if zeros[0] != zeros[1] {
			want = sign(int(zeros[0] - zeros[1]))
		}
		if got := sign(naturalCompare(a, b)); got != want {
			t.Fatalf("naturalCompare(%q, %q) = %d, want %d (%d, %d)", a, b, got, want, v[0], v[1])
		}
	}, pbt.Checks(5000))
}

// desc is the indexes of the items under items[i]: those after it of a
// greater level, up to one of its level or less.
func desc(items []fi.Item, level func(*fi.Item) int, i int) []int {
	var out []int
	for j := i + 1; j < len(items) && level(&items[j]) > level(&items[i]); j++ {
		out = append(out, j)
	}
	return out
}

// sortTree keeps the items, puts those under an item right after it, and
// puts the items of one parent (or the top) in the order of the sort, trees
// first if treesFirst, the equal ones as they were.
func TestPBTSortTree(t *testing.T) {
	methods := []string{"", "filename", "FILENAME", "natural", "NATURAL", "extension", "EXTENSION", "size"}
	level := func(it *fi.Item) int { return it.Level }
	pbt.Check(t, func(t *pbt.T) {
		n := pbt.IntRange(0, 40).Draw(t, "n")
		var items []fi.Item
		for i := range n {
			name := nameGen(true).Draw(t, "name")
			items = append(items, fi.Item{
				Word:     strconv.Itoa(i), // The index in the input.
				TreePath: "/dir/" + name,
				IsTree:   pbt.Bool().Draw(t, "isTree"),
				Level:    pbt.IntRange(0, 3).Draw(t, "level"),
			})
		}
		method := pbt.SampledFrom(methods).Draw(t, "method")
		treesFirst := pbt.Bool().Draw(t, "treesFirst")
		less := sortFunc(method)
		got := sortTree(slices.Clone(items), level, less, treesFirst)

		show := func(items []fi.Item) string {
			var s []string
			for _, it := range items {
				s = append(s, fmt.Sprintf("%s:%d:%v:%q", it.Word, it.Level, it.IsTree, strings.TrimPrefix(it.TreePath, "/dir/")))
			}
			return strings.Join(s, " ")
		}
		fail := func(format string, args ...any) {
			t.Fatalf("sort %q, treesFirst %v\nin:  %s\nout: %s\n%s", method, treesFirst, show(items), show(got), fmt.Sprintf(format, args...))
		}

		// The same items.
		at := make([]int, len(items)) // at[i]: the place of items[i] in got.
		seen := make([]bool, len(items))
		if len(got) != len(items) {
			fail("%d items, want %d", len(got), len(items))
		}
		for k, it := range got {
			i, _ := strconv.Atoi(it.Word)
			if seen[i] || !sameItem(it, items[i]) {
				fail("item %d is not one of the input", k)
			}
			seen[i] = true
			at[i] = k
		}

		// The items under each item are right after it, in any order.
		for i := range items {
			d := desc(items, level, i)
			var places []int
			for _, j := range d {
				places = append(places, at[j])
			}
			slices.Sort(places)
			for k, p := range places {
				if p != at[i]+1+k {
					fail("the items under %d are not right after it", i)
				}
			}
		}

		// The items of one parent: the parent of items[i] is the last item
		// before it that it is under (-1: the top).
		parent := make([]int, len(items))
		for i := range items {
			parent[i] = -1
			for j := i - 1; j >= 0; j-- {
				if slices.Contains(desc(items, level, j), i) {
					parent[i] = j
					break
				}
			}
		}
		for i := range items {
			for j := range items {
				if i == j || parent[i] != parent[j] || at[i] > at[j] {
					continue
				}
				// items[i] is before items[j], of one parent.
				x, y := &items[i], &items[j]
				c := 0
				if treesFirst && x.IsTree != y.IsTree {
					if !x.IsTree {
						fail("%d (no tree) before %d (a tree)", i, j)
					}
					continue
				}
				if less != nil {
					c = less(x, y)
				}
				if c > 0 || (c == 0 && i > j) {
					fail("%d before %d: compare %d", i, j, c)
				}
			}
		}
	}, pbt.Checks(3000))
}

func sameItem(a, b fi.Item) bool {
	return a.Word == b.Word && a.TreePath == b.TreePath && a.IsTree == b.IsTree && a.Level == b.Level
}
