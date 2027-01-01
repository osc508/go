package osc508

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Why a tree can't be sent. These are bugs in the program: the terminal would
// turn the tree down too.
var (
	ErrNoRoot          = errors.New("osc508: the tree has no root")
	ErrTooDeep         = errors.New("osc508: the tree is more than 64 levels deep")
	ErrTooManyNodes    = errors.New("osc508: the tree has more nodes than the terminal takes")
	ErrTooManyChildren = errors.New("osc508: an element has more than 2000 children")
	ErrTooLarge        = errors.New("osc508: the update is larger than the terminal takes")
)

// node is an element as it goes on the wire (§7.3).
type node struct {
	ID          uint32  `json:"id"`
	Role        Role    `json:"role"`
	Label       string  `json:"label,omitzero"`
	Value       *string `json:"value,omitzero"`
	Description string  `json:"description,omitzero"`
	Placeholder string  `json:"placeholder,omitzero"`
	Lang        string  `json:"lang,omitzero"`

	Children      []uint32       `json:"children,omitempty"`
	Actions       []ActionName   `json:"actions,omitempty"`
	CustomActions []CustomAction `json:"custom_actions,omitempty"`

	Selected State `json:"selected,omitzero"`
	Checked  State `json:"checked,omitzero"`
	Expanded State `json:"expanded,omitzero"`
	Pressed  State `json:"pressed,omitzero"`
	HasPopup Popup `json:"has_popup,omitzero"`

	Orientation Orientation `json:"orientation,omitzero"`

	Busy            bool `json:"busy,omitzero"`
	Disabled        bool `json:"disabled,omitzero"`
	Required        bool `json:"required,omitzero"`
	Invalid         bool `json:"invalid,omitzero"`
	Secret          bool `json:"secret,omitzero"`
	Multiline       bool `json:"multiline,omitzero"`
	Multiselectable bool `json:"multiselectable,omitzero"`
	ReadOnly        bool `json:"readonly,omitzero"`

	Num  *float64 `json:"num,omitzero"`
	Min  *float64 `json:"min,omitzero"`
	Max  *float64 `json:"max,omitzero"`
	Step *float64 `json:"step,omitzero"`

	Pos   int  `json:"pos,omitzero"`
	Size  int  `json:"size,omitzero"`
	Level int  `json:"level,omitzero"`
	Rows  int  `json:"rows,omitzero"`
	Cols  int  `json:"cols,omitzero"`
	Row   *int `json:"row,omitzero"`
	Col   *int `json:"col,omitzero"`

	Live        Live       `json:"live,omitzero"`
	LabelledBy  []uint32   `json:"labelled_by,omitempty"`
	DescribedBy []uint32   `json:"described_by,omitempty"`
	Controls    []uint32   `json:"controls,omitempty"`
	Active      uint32     `json:"active_descendant,omitzero"`
	Selection   *Selection `json:"selection,omitzero"`
	Bounds      *Bounds    `json:"bounds,omitzero"`
}

// update is an update's payload (§8.1).
type update struct {
	Seq          uint64            `json:"seq"`
	Full         bool              `json:"full,omitzero"`
	Root         uint32            `json:"root,omitzero"`
	Focus        uint32            `json:"focus,omitzero"`
	Name         string            `json:"name,omitzero"`
	Presentation string            `json:"presentation,omitzero"`
	Region       json.RawMessage   `json:"region,omitempty"`
	Nodes        []json.RawMessage `json:"nodes,omitempty"`
}

// compiled is a tree with ids, ready to compare and send. Nodes are kept as
// their JSON, so a later change to the program's elements can't reach them.
type compiled struct {
	root, focus  uint32
	presentation Presentation
	region       json.RawMessage
	nodes        map[uint32]json.RawMessage
	order        []uint32
	keys         map[uint32]string
	accepts      map[uint32][]ActionName
	custom       map[uint32][]int
	lines        map[uint32]bool
}

// compiler gives elements ids that stay the same for as long as their keys do.
type compiler struct {
	ids  map[string]uint32
	next uint32
}

func (c *compiler) id(key string) uint32 {
	if id, ok := c.ids[key]; ok {
		return id
	}
	if c.ids == nil {
		c.ids = map[string]uint32{}
	}
	c.next++
	c.ids[key] = c.next
	return c.next
}

func (c *compiler) compile(tree Tree, maxNodes int) (*compiled, error) {
	if tree.Root == nil {
		return nil, ErrNoRoot
	}
	out := &compiled{
		presentation: tree.Presentation,
		region:       json.RawMessage("null"),
		nodes:        map[uint32]json.RawMessage{},
		keys:         map[uint32]string{},
		accepts:      map[uint32][]ActionName{},
		custom:       map[uint32][]int{},
		lines:        map[uint32]bool{},
	}
	if tree.Region != nil {
		if region := tree.Region.bounded(); region != nil {
			out.region, _ = json.Marshal(region)
		}
	}

	// Ids first, because relationships can point forwards.
	type placed struct {
		element  *Element
		key      string
		children []uint32
	}
	var all []*placed
	used := map[string]bool{}
	var place func(e *Element, fallback string, depth int) (uint32, error)
	place = func(e *Element, fallback string, depth int) (uint32, error) {
		switch {
		case depth > maxDepth:
			return 0, ErrTooDeep
		case len(e.Children) > maxChildren:
			return 0, ErrTooManyChildren
		case len(all) >= maxNodes:
			return 0, ErrTooManyNodes
		}
		key := e.Key
		if key == "" {
			key = fallback
		}
		// A second element with a key is named after its place, so that the rest
		// of the tree still gets through.
		if used[key] {
			key = fallback
		}
		for used[key] {
			key += "\x00"
		}
		used[key] = true
		p := &placed{element: e, key: key}
		all = append(all, p)
		id := c.id(key)
		for i, child := range e.Children {
			if child == nil {
				continue
			}
			childID, err := place(child, key+"\x00/"+strconv.Itoa(i), depth+1)
			if err != nil {
				return 0, err
			}
			p.children = append(p.children, childID)
		}
		return id, nil
	}
	root, err := place(tree.Root, "\x00root", 1)
	if err != nil {
		return nil, err
	}

	known := func(key string) uint32 {
		if key != "" && used[key] {
			return c.ids[key]
		}
		return 0
	}
	related := func(keys []string) []uint32 {
		var ids []uint32
		for _, key := range keys {
			if id := known(key); id != 0 {
				ids = append(ids, id)
			}
		}
		return ids
	}
	for _, p := range all {
		n := wire(p.element)
		n.ID = c.ids[p.key]
		n.Children = p.children
		n.LabelledBy = related(p.element.LabelledBy)
		n.DescribedBy = related(p.element.DescribedBy)
		n.Controls = related(p.element.Controls)
		n.Active = known(p.element.ActiveDescendant)
		data, err := encode(n)
		if err != nil {
			return nil, fmt.Errorf("osc508: %w", err)
		}
		out.nodes[n.ID] = data
		out.order = append(out.order, n.ID)
		out.keys[n.ID] = p.key
		out.accepts[n.ID] = n.Actions
		out.lines[n.ID] = p.element.hasLines()
		for _, a := range n.CustomActions {
			out.custom[n.ID] = append(out.custom[n.ID], a.ID)
		}
	}
	out.root = root
	out.focus = known(tree.Focus)
	if out.focus == 0 {
		out.focus = root
	}
	c.forget(out)
	return out, nil
}

// forget drops ids that have been gone a while, so scrolling through a long
// history doesn't keep every row of it.
func (c *compiler) forget(current *compiled) {
	if len(c.ids) < 4096+4*len(current.nodes) {
		return
	}
	for key, id := range c.ids {
		if _, ok := current.nodes[id]; !ok {
			delete(c.ids, key)
		}
	}
}

// wire copies an element, making it fit the limits (§13) and the rules on
// text (§12.1). Text that's too long is cut rather than refused.
func wire(e *Element) node {
	n := node{
		Role:        e.Role,
		Label:       clean(e.Label, maxText, false),
		Description: clean(e.Description, maxText, false),
		Placeholder: clean(e.Placeholder, maxText, false),
		Lang:        clean(e.Lang, maxText, false),
		Selected:    e.Selected,
		Checked:     e.Checked,
		Expanded:    e.Expanded,
		Pressed:     e.Pressed,
		HasPopup:    e.HasPopup,
		Orientation: e.Orientation,

		Busy:            e.Busy,
		Disabled:        e.Disabled,
		Required:        e.Required,
		Invalid:         e.Invalid,
		Secret:          e.Secret,
		Multiline:       e.Multiline,
		Multiselectable: e.Multiselectable,
		ReadOnly:        e.ReadOnly,

		Num: finite(e.Num), Min: finite(e.Min), Max: finite(e.Max), Step: finite(e.Step),
		Pos: max(e.Pos, 0), Size: max(e.Size, 0), Level: max(e.Level, 0),
		Rows: max(e.Rows, 0), Cols: max(e.Cols, 0), Row: index(e.Row), Col: index(e.Col),
		Live: e.Live, Bounds: e.Bounds.cells(),
	}
	for _, a := range e.Actions {
		if a != 0 && a != ActionCustom { // CustomActions says that (§9.1)
			n.Actions = append(n.Actions, a)
		}
	}
	for _, a := range e.CustomActions {
		if a.ID >= 1 && a.ID <= 65535 && len(n.CustomActions) < maxCustomActions {
			n.CustomActions = append(n.CustomActions, CustomAction{a.ID, clean(a.Label, maxText, false)})
		}
	}
	if e.Secret {
		return n // never its value, nor how long it is (§12.3)
	}
	value := clean(e.Value, maxValue, e.hasLines())
	if value != "" || e.sendsEmpty() {
		n.Value = &value
	}
	if e.Selection != nil {
		length := utf8.RuneCountInString(value)
		clamp := func(i int) int { return min(max(i, 0), length) }
		n.Selection = &Selection{clamp(e.Selection.Anchor), clamp(e.Selection.Focus)}
	}
	return n
}

// hasLines reports whether the element's value can have more than one line.
func (e *Element) hasLines() bool {
	return e.Multiline || e.Role == RoleDocument || e.Role == RoleCode || e.Role == RoleLog
}

// sendsEmpty reports whether an empty value means that a field or a status is
// empty, rather than that the element has no value. A combobox needs a caret or
// set_value to count, because one that only opens a menu isn't a text field
// (§7.10). A status with a label or children can have its text there instead.
func (e *Element) sendsEmpty() bool {
	switch e.Role {
	case RoleTextbox, RoleSearchbox:
		return true
	case RoleStatus:
		if e.Label == "" && len(e.Children) == 0 {
			return true
		}
	}
	return e.Selection != nil || slices.Contains(e.Actions, ActionSetValue) && e.Num == nil
}

// finite leaves out a number that JSON can't have.
func finite(f *float64) *float64 {
	if f == nil || math.IsNaN(*f) || math.IsInf(*f, 0) {
		return nil
	}
	return f
}

// index leaves out a number that isn't from 0.
func index(i *int) *int {
	if i == nil || *i < 0 {
		return nil
	}
	return i
}

// bounded is a region that terminals take (§8.6). One without rows, or with more
// than a terminal can have, is no region, and a cursor outside it is on the last
// row.
func (r *Region) bounded() *Region {
	if r.Rows <= 0 || r.Rows > maxCells {
		return nil
	}
	cursor := index(r.Cursor)
	if cursor != nil && *cursor >= r.Rows {
		cursor = nil
	}
	return &Region{Rows: r.Rows, Cursor: cursor}
}

// cells is the part of the bounds that isn't above or to the left of the screen
// (§7.5), in numbers that terminals take.
func (b *Bounds) cells() *Bounds {
	if b == nil {
		return nil
	}
	col, row := max(b.Col, 0), max(b.Row, 0)
	fit := func(i int) int { return min(max(i, 0), maxCells) }
	return &Bounds{
		Col: fit(col), Row: fit(row), Cols: fit(b.Col + b.Cols - col), Rows: fit(b.Row + b.Rows - row),
	}
}

// typed is text for the program to put in an element, without control characters
// that nobody could have typed into it.
func typed(s string, lines bool) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && (!lines || (r != '\n' && r != '\t')) {
			return -1
		}
		return r
	}, s)
}

// clean replaces each control character with a space, so offsets into the
// text still hold, and cuts it to size without splitting a character.
func clean(s string, limit int, lines bool) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && (!lines || (r != '\n' && r != '\t')) {
			return ' '
		}
		return r
	}, s)
	if len(s) <= limit {
		return s
	}
	const ellipsis = "…"
	cut := limit - len(ellipsis)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ellipsis
}

// encode is json.Marshal without the escapes meant for HTML, which would make
// a diff full of angle brackets several times larger.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// full is an update that stands on its own.
func (t *compiled) full(name string, seq uint64) update {
	u := update{
		Seq: seq, Full: true, Root: t.root, Focus: t.focus, Name: name,
		Presentation: t.presentation.String(), Region: t.region,
	}
	for _, id := range t.order {
		u.Nodes = append(u.Nodes, t.nodes[id])
	}
	return u
}

// since is an update from an earlier tree to this one, and whether anything
// changed. Nodes that have gone are left for the terminal to notice (§8.3).
func (t *compiled) since(old *compiled, seq uint64) (update, bool) {
	u := update{Seq: seq}
	for _, id := range t.order {
		if !bytes.Equal(t.nodes[id], old.nodes[id]) {
			u.Nodes = append(u.Nodes, t.nodes[id])
		}
	}
	changed := len(u.Nodes) > 0
	if t.root != old.root {
		u.Root, changed = t.root, true
	}
	if t.focus != old.focus {
		u.Focus, changed = t.focus, true
	}
	if t.presentation != old.presentation {
		u.Presentation, changed = t.presentation.String(), true
	}
	if !bytes.Equal(t.region, old.region) {
		u.Region, changed = t.region, true
	}
	return u, changed
}

// takes reports whether the element with this id listed the action. Terminals
// aren't meant to send others, so one that does isn't passed on.
func (t *compiled) takes(id uint32, name ActionName, customID int) bool {
	if name == ActionCustom {
		return slices.Contains(t.custom[id], customID)
	}
	return slices.Contains(t.accepts[id], name)
}
