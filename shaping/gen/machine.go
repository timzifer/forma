package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// A machine is made of a grammar: categories, expressions over them, and rules
// that name kinds of syllables.
type machine struct {
	cats  map[string]int
	names []string
	exprs map[string]*node
	kinds []string // in the order in which they first come up
	rules []rule
}

type rule struct {
	kind int
	expr *node
}

type node struct {
	op   byte // 'c' category, '.' sequence, '|' choice, '*' repetition, 'e' empty, 'a' any
	cat  int
	a, b *node
}

func parseMachine(src string) *machine {
	m := &machine{cats: map[string]int{}, exprs: map[string]*node{"any": {op: 'a'}}}
	for line := range strings.Lines(src) {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if name, e, ok := strings.Cut(line, ":"); ok {
			k := slices.Index(m.kinds, name)
			if k < 0 {
				k = len(m.kinds)
				m.kinds = append(m.kinds, name)
			}
			m.rules = append(m.rules, rule{k, m.parse(e)})
			continue
		}
		name, e, _ := strings.Cut(line, "=")
		name, e = strings.TrimSpace(name), strings.TrimSpace(e)
		if n, err := strconv.Atoi(e); err == nil {
			m.cats[name] = n
			m.names = append(m.names, name)
			m.exprs[name] = &node{op: 'c', cat: n}
			continue
		}
		m.exprs[name] = m.parse(e)
	}
	return m
}

type parser struct {
	m *machine
	s string
}

func (m *machine) parse(s string) *node {
	p := &parser{m, s}
	n := p.choice()
	if p.peek() != 0 {
		log.Fatalf("%q: cannot parse %q", s, p.s)
	}
	return n
}

func (p *parser) peek() byte {
	if p.s = strings.TrimSpace(p.s); p.s == "" {
		return 0
	}
	return p.s[0]
}

func (p *parser) choice() *node {
	n := p.sequence()
	for p.peek() == '|' {
		p.s = p.s[1:]
		n = &node{op: '|', a: n, b: p.sequence()}
	}
	return n
}

func (p *parser) sequence() *node {
	n := p.item()
	for {
		switch c := p.peek(); {
		case c == '.':
			p.s = p.s[1:]
		case c == 0 || c == '|' || c == ')':
			return n
		}
		n = &node{op: '.', a: n, b: p.item()}
	}
}

func (p *parser) item() *node {
	var n *node
	if p.peek() == '(' {
		p.s = p.s[1:]
		n = p.choice()
		if p.peek() != ')' {
			log.Fatal("missing ) before ", p.s)
		}
		p.s = p.s[1:]
	} else {
		i := strings.IndexFunc(p.s, func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if i < 0 {
			i = len(p.s)
		}
		n = p.m.exprs[p.s[:i]]
		if n == nil {
			log.Fatalf("unknown name before %q", p.s)
		}
		p.s = p.s[i:]
	}
	for {
		switch p.peek() {
		case '*':
			n = &node{op: '*', a: n}
		case '+':
			n = &node{op: '.', a: n, b: &node{op: '*', a: n}}
		case '?':
			n = &node{op: '|', a: n, b: &node{op: 'e'}}
		default:
			return n
		}
		p.s = p.s[1:]
	}
}

// An nfa state has edges for a category and empty ones.
type nfa struct {
	edges  []edge
	accept int // rule
}

type edge struct{ cat, to int }

const (
	empty = -1
	none  = -1
)

type automaton struct{ states []nfa }

func (n *automaton) state() int {
	n.states = append(n.states, nfa{accept: none})
	return len(n.states) - 1
}

func (n *automaton) edge(from, cat, to int) {
	n.states[from].edges = append(n.states[from].edges, edge{cat, to})
}

const categories = 64

func (n *automaton) build(e *node, from int) (to int) {
	switch e.op {
	case 'c':
		to = n.state()
		n.edge(from, e.cat, to)
	case 'a':
		to = n.state()
		for c := range categories {
			n.edge(from, c, to)
		}
	case 'e':
		return from
	case '.':
		return n.build(e.b, n.build(e.a, from))
	case '|':
		to = n.state()
		for _, x := range [2]*node{e.a, e.b} {
			s := n.state()
			n.edge(from, empty, s)
			n.edge(n.build(x, s), empty, to)
		}
	case '*':
		to = n.state()
		n.edge(from, empty, to)
		s := n.state()
		n.edge(to, empty, s)
		n.edge(n.build(e.a, s), empty, to)
	}
	return to
}

// compile returns the smallest table: for each state the next one for each
// category, with 0 for none, and the rule it accepts plus one. The first state
// is 1.
func (m *machine) compile() (next [][categories]int, accept []int) {
	n := &automaton{}
	start := n.state()
	for i, r := range m.rules {
		s := n.state()
		n.edge(start, empty, s)
		n.states[n.build(r.expr, s)].accept = i
	}
	closure := func(in []int) []int {
		seen := map[int]bool{}
		for len(in) > 0 {
			s := in[len(in)-1]
			in = in[:len(in)-1]
			if seen[s] {
				continue
			}
			seen[s] = true
			for _, e := range n.states[s].edges {
				if e.cat == empty {
					in = append(in, e.to)
				}
			}
		}
		return slices.Sorted(maps.Keys(seen))
	}
	index := map[string]int{"[]": 0}
	sets := [][]int{nil}
	add := func(set []int) int {
		k := fmt.Sprint(set)
		i, ok := index[k]
		if !ok {
			i = len(sets)
			index[k] = i
			sets = append(sets, set)
		}
		return i
	}
	add(closure([]int{start}))
	for i := 0; i < len(sets); i++ {
		var row [categories]int
		best := len(m.rules)
		for c := range row {
			var to []int
			for _, s := range sets[i] {
				for _, e := range n.states[s].edges {
					if e.cat == c {
						to = append(to, e.to)
					}
				}
			}
			row[c] = add(closure(to))
		}
		for _, s := range sets[i] {
			if a := n.states[s].accept; a != none {
				best = min(best, a)
			}
		}
		next = append(next, row)
		if best < len(m.rules) {
			accept = append(accept, m.rules[best].kind+1)
		} else {
			accept = append(accept, 0)
		}
	}
	// Nothing accepts the empty text.
	accept[1] = 0

	group := slices.Clone(accept)
	for {
		keys := map[string]int{}
		var g []int
		for i, row := range next {
			k := make([]int, 0, categories+1)
			k = append(k, group[i])
			for _, t := range row {
				k = append(k, group[t])
			}
			s := fmt.Sprint(k)
			if _, ok := keys[s]; !ok {
				keys[s] = len(keys)
			}
			g = append(g, keys[s])
		}
		if slices.Equal(g, group) {
			break
		}
		group = g
	}
	size := slices.Max(group) + 1
	small, ok := make([][categories]int, size), make([]int, size)
	for i, g := range group {
		for c, t := range next[i] {
			small[g][c] = group[t]
		}
		ok[g] = accept[i]
	}
	return small, ok
}

// write writes the constants and the table of a machine. Categories that are
// alike everywhere share a column.
func (m *machine) write(w io.Writer, name string) {
	next, accept := m.compile()
	if len(next) > 255 {
		log.Fatal(name, ": too many states")
	}
	fmt.Fprintf(w, "// Categories of characters and kinds of syllables, from grammar/%s.txt.\nconst (\n", name)
	for _, c := range m.names {
		fmt.Fprintf(w, "%s%s = %d\n", name, strings.ToUpper(c[:1])+c[1:], m.cats[c])
	}
	fmt.Fprintf(w, "\n")
	for i, k := range m.kinds {
		fmt.Fprintf(w, "%s%s = %d\n", name, k, i)
	}
	fmt.Fprintf(w, ")\n\n")
	columns := map[string]int{}
	var column, rows bytes.Buffer
	var table [][]int
	for c := range categories {
		col := make([]int, len(next))
		for s := range next {
			col[s] = next[s][c]
		}
		k := fmt.Sprint(col)
		i, ok := columns[k]
		if !ok {
			i = len(columns)
			columns[k] = i
			table = append(table, col)
		}
		column.WriteByte(byte(i))
	}
	for s := range next {
		for _, col := range table {
			rows.WriteByte(byte(col[s]))
		}
	}
	var acc bytes.Buffer
	for _, a := range accept {
		acc.WriteByte(byte(a))
	}
	fmt.Fprintf(w, "var %sMachine = machine{\nwidth: %d,\ncolumn: %s,\naccept: %s,\nnext: %s,\n}\n\n", name, len(table), text(column.Bytes()), text(acc.Bytes()), text(rows.Bytes()))
	log.Printf("%s: %d states, %d columns", name, len(next), len(table))
}

// text writes bytes as strings on lines of 32.
func text(b []byte) string {
	var s strings.Builder
	for i := 0; i < len(b); i += 32 {
		if i > 0 {
			s.WriteString(" +\n")
		}
		s.WriteByte('"')
		for _, c := range b[i:min(i+32, len(b))] {
			fmt.Fprintf(&s, "\\x%02x", c)
		}
		s.WriteByte('"')
	}
	return s.String()
}
