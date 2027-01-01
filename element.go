package osc508

import (
	"encoding/json"
	"fmt"
	"slices"
	"unicode/utf8"
)

// nameOf is a constant's name in the protocol, from the names of its type.
func nameOf[T ~uint8](names []string, value T, kind string) string {
	if int(value) < len(names) {
		return names[value]
	}
	return fmt.Sprintf("%s(%d)", kind, uint8(value))
}

// named is the constant with a name.
func named[T ~uint8](names []string, name string, kind string) (T, error) {
	// A type without a name for its zero value has an empty one there.
	if i := slices.Index(names, name); i >= 0 && name != "" {
		return T(i), nil
	}
	return 0, fmt.Errorf("osc508: %q isn't a %s", name, kind)
}

// Role says what an element is. Roles are ARIA's (§7.6). The zero value is
// RoleGeneric.
type Role uint8

const (
	RoleGeneric Role = iota
	RoleGroup
	RoleRegion
	RoleHeading
	RoleParagraph
	RoleText
	RoleSeparator
	RoleToolbar
	RoleDocument
	RoleLog
	RoleStatus
	RoleAlert
	RoleTimer
	RoleFigure
	RoleImage
	RoleNote
	RoleCode
	RoleTerminal

	RoleButton
	RoleLink
	RoleCheckbox
	RoleRadio
	RoleRadioGroup
	RoleSwitch
	RoleTextbox
	RoleSearchbox
	RoleCombobox
	RoleSlider
	RoleSpinButton
	RoleProgressBar
	RoleMeter
	RoleScrollbar

	RoleList
	RoleListItem
	RoleListbox
	RoleOption
	RoleMenu
	RoleMenuBar
	RoleMenuItem
	RoleMenuItemCheckbox
	RoleMenuItemRadio
	RoleTabList
	RoleTab
	RoleTabPanel
	RoleTree
	RoleTreeItem
	RoleTable
	RoleGrid
	RoleRow
	RoleRowGroup
	RoleCell
	RoleGridCell
	RoleColumnHeader
	RoleRowHeader

	RoleDialog
	RoleAlertDialog
	RoleTooltip
)

var roleNames = [...]string{
	RoleGeneric:          "generic",
	RoleGroup:            "group",
	RoleRegion:           "region",
	RoleHeading:          "heading",
	RoleParagraph:        "paragraph",
	RoleText:             "text",
	RoleSeparator:        "separator",
	RoleToolbar:          "toolbar",
	RoleDocument:         "document",
	RoleLog:              "log",
	RoleStatus:           "status",
	RoleAlert:            "alert",
	RoleTimer:            "timer",
	RoleFigure:           "figure",
	RoleImage:            "image",
	RoleNote:             "note",
	RoleCode:             "code",
	RoleTerminal:         "terminal",
	RoleButton:           "button",
	RoleLink:             "link",
	RoleCheckbox:         "checkbox",
	RoleRadio:            "radio",
	RoleRadioGroup:       "radiogroup",
	RoleSwitch:           "switch",
	RoleTextbox:          "textbox",
	RoleSearchbox:        "searchbox",
	RoleCombobox:         "combobox",
	RoleSlider:           "slider",
	RoleSpinButton:       "spinbutton",
	RoleProgressBar:      "progressbar",
	RoleMeter:            "meter",
	RoleScrollbar:        "scrollbar",
	RoleList:             "list",
	RoleListItem:         "listitem",
	RoleListbox:          "listbox",
	RoleOption:           "option",
	RoleMenu:             "menu",
	RoleMenuBar:          "menubar",
	RoleMenuItem:         "menuitem",
	RoleMenuItemCheckbox: "menuitemcheckbox",
	RoleMenuItemRadio:    "menuitemradio",
	RoleTabList:          "tablist",
	RoleTab:              "tab",
	RoleTabPanel:         "tabpanel",
	RoleTree:             "tree",
	RoleTreeItem:         "treeitem",
	RoleTable:            "table",
	RoleGrid:             "grid",
	RoleRow:              "row",
	RoleRowGroup:         "rowgroup",
	RoleCell:             "cell",
	RoleGridCell:         "gridcell",
	RoleColumnHeader:     "columnheader",
	RoleRowHeader:        "rowheader",
	RoleDialog:           "dialog",
	RoleAlertDialog:      "alertdialog",
	RoleTooltip:          "tooltip",
}

// String is the role's name in the protocol.
func (r Role) String() string { return nameOf(roleNames[:], r, "Role") }

// MarshalText writes the role's name in the protocol.
func (r Role) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// UnmarshalText reads what MarshalText writes.
func (r *Role) UnmarshalText(text []byte) (err error) {
	*r, err = named[Role](roleNames[:], string(text), "Role")
	return err
}

// State is a true or false that can also be left out, which is what the zero
// value does. "Not selected" and "can't be selected" are different things.
type State uint8

const (
	Unset State = iota
	False
	True
	// Mixed is for Checked only. It is only for a `checkbox` or
	// `menuitemcheckbox` that stands for several others, when only some of them
	// are checked (§7.3). Terminals take it for false on a `radio`,
	// `menuitemradio` or `switch`.
	Mixed
)

// StateOf converts a bool.
func StateOf(b bool) State {
	if b {
		return True
	}
	return False
}

// String is "true", "false", "mixed", or "unset".
func (s State) String() string {
	return [...]string{"unset", "false", "true", "mixed"}[s]
}

// MarshalJSON writes true, false or "mixed".
func (s State) MarshalJSON() ([]byte, error) {
	switch s {
	case True:
		return []byte("true"), nil
	case Mixed:
		return []byte(`"mixed"`), nil
	default:
		return []byte("false"), nil
	}
}

// UnmarshalJSON reads what MarshalJSON writes.
func (s *State) UnmarshalJSON(data []byte) error {
	if string(data) == `"mixed"` {
		*s = Mixed
		return nil
	}
	var b bool
	if err := json.Unmarshal(data, &b); err != nil {
		return err
	}
	*s = StateOf(b)
	return nil
}

// Popup is what an element opens (§7.3). The zero value leaves it out.
type Popup uint8

const (
	PopupMenu Popup = iota + 1
	PopupListbox
	PopupTree
	PopupGrid
	PopupDialog
)

var popupNames = [...]string{
	PopupMenu:    "menu",
	PopupListbox: "listbox",
	PopupTree:    "tree",
	PopupGrid:    "grid",
	PopupDialog:  "dialog",
}

// String is the popup's name in the protocol.
func (p Popup) String() string { return nameOf(popupNames[:], p, "Popup") }

// MarshalText writes the popup's name in the protocol.
func (p Popup) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

// UnmarshalText reads what MarshalText writes.
func (p *Popup) UnmarshalText(text []byte) (err error) {
	*p, err = named[Popup](popupNames[:], string(text), "Popup")
	return err
}

// Orientation is which way an element runs (§7.3). The zero value leaves it out.
type Orientation uint8

const (
	OrientationHorizontal Orientation = iota + 1
	OrientationVertical
)

var orientationNames = [...]string{
	OrientationHorizontal: "horizontal",
	OrientationVertical:   "vertical",
}

// String is the orientation's name in the protocol.
func (o Orientation) String() string { return nameOf(orientationNames[:], o, "Orientation") }

// MarshalText writes the orientation's name in the protocol.
func (o Orientation) MarshalText() ([]byte, error) { return []byte(o.String()), nil }

// UnmarshalText reads what MarshalText writes.
func (o *Orientation) UnmarshalText(text []byte) (err error) {
	*o, err = named[Orientation](orientationNames[:], string(text), "Orientation")
	return err
}

// Live says how changes to an element are announced (§7.4). The zero value
// leaves it out.
type Live uint8

const (
	LiveOff Live = iota + 1
	LivePolite
	LiveAssertive
)

var liveNames = [...]string{
	LiveOff:       "off",
	LivePolite:    "polite",
	LiveAssertive: "assertive",
}

// String is the setting's name in the protocol.
func (l Live) String() string { return nameOf(liveNames[:], l, "Live") }

// MarshalText writes the setting's name in the protocol.
func (l Live) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// UnmarshalText reads what MarshalText writes.
func (l *Live) UnmarshalText(text []byte) (err error) {
	*l, err = named[Live](liveNames[:], string(text), "Live")
	return err
}

// Priority says how soon an announcement is spoken.
type Priority uint8

const (
	// PriorityPolite waits until the screen reader has finished speaking. The
	// default.
	PriorityPolite Priority = iota
	// PriorityAssertive interrupts.
	PriorityAssertive
)

var priorityNames = [...]string{
	PriorityPolite:    "polite",
	PriorityAssertive: "assertive",
}

// String is the priority's name in the protocol.
func (p Priority) String() string { return nameOf(priorityNames[:], p, "Priority") }

// MarshalText writes the priority's name in the protocol.
func (p Priority) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

// UnmarshalText reads what MarshalText writes.
func (p *Priority) UnmarshalText(text []byte) (err error) {
	*p, err = named[Priority](priorityNames[:], string(text), "Priority")
	return err
}

// CustomAction is an action of the program's own (§9.2). ID is 1 to 65535.
type CustomAction struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

// Selection is a caret, when both ends are equal, or a selection, counted in
// code points into Value.
type Selection struct {
	Anchor int `json:"anchor"`
	Focus  int `json:"focus"`
}

// Caret is a caret after a number of code points, with nothing selected.
func Caret(codePoints int) *Selection {
	return &Selection{Anchor: codePoints, Focus: codePoints}
}

// SelectionFromBytes converts indexes into value, the element's text, to a
// selection. They're the same for a caret.
func SelectionFromBytes(value string, anchor, focus int) *Selection {
	count := func(index int) int {
		return utf8.RuneCountInString(value[:min(max(index, 0), len(value))])
	}
	return &Selection{Anchor: count(anchor), Focus: count(focus)}
}

// Bytes converts a selection to indexes into value, the element's text.
func (s Selection) Bytes(value string) (anchor, focus int) {
	index := func(codePoints int) int {
		for at := range value {
			if codePoints <= 0 {
				return at
			}
			codePoints--
		}
		return len(value)
	}
	return index(s.Anchor), index(s.Focus)
}

// Bounds is a rectangle of cells, relative to the program's region: the whole
// screen for a fullscreen program. Terminals use it to show what a screen reader
// is reading, so give it to the focused element and to those that take actions.
type Bounds struct {
	Col, Row, Cols, Rows int
}

// Clip is the part of the bounds that's inside to, such as the screen or the
// pane that the element is in. It's nil if no cell of them is, or if either is
// nil.
func (b *Bounds) Clip(to *Bounds) *Bounds {
	if b == nil || to == nil {
		return nil
	}
	col, row := max(b.Col, to.Col), max(b.Row, to.Row)
	cols := min(b.Col+b.Cols, to.Col+to.Cols) - col
	rows := min(b.Row+b.Rows, to.Row+to.Rows) - row
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return &Bounds{Col: col, Row: row, Cols: cols, Rows: rows}
}

// Union is the smallest rectangle around both, such as for a label and the field
// next to it. One that's nil or has no cells doesn't count, and without any
// other it's nil.
func (b *Bounds) Union(other *Bounds) *Bounds {
	// Clipping to itself copies it, or gives nil if it's empty.
	b, other = b.Clip(b), other.Clip(other)
	if b == nil {
		return other
	}
	if other == nil {
		return b
	}
	col, row := min(b.Col, other.Col), min(b.Row, other.Row)
	return &Bounds{
		Col: col, Row: row,
		Cols: max(b.Col+b.Cols, other.Col+other.Cols) - col,
		Rows: max(b.Row+b.Rows, other.Row+other.Rows) - row,
	}
}

// MarshalJSON writes [col, row, cols, rows].
func (b Bounds) MarshalJSON() ([]byte, error) {
	return json.Marshal([4]int{b.Col, b.Row, b.Cols, b.Rows})
}

// UnmarshalJSON reads what MarshalJSON writes.
func (b *Bounds) UnmarshalJSON(data []byte) error {
	var a [4]int
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*b = Bounds{a[0], a[1], a[2], a[3]}
	return nil
}

// Element is one control and what's inside it (§7.3). The zero value of a
// field leaves it out.
type Element struct {
	// Key names the element, and has to be the same from one tree to the
	// next for the terminal to see it as the same element. Use something that
	// belongs to the thing shown, such as a file's path, rather than its row.
	// Keys are unique in the whole tree. An element with no key is named after
	// its parent and place in it, and so is one whose key is already taken.
	//
	// Items in a list need a key. Without one, an item that scrolls into
	// another's place looks like the same item with a new label (§7.2).
	Key string

	Role  Role
	Label string
	// Value is the element's text. An empty one is sent only for a textbox, a
	// searchbox, a status without a Label or Children, and an element with a
	// Selection or with ActionSetValue and no Num. A combobox that the user types
	// in needs one of those last two, or the terminal takes it for one that only
	// opens a menu.
	Value       string
	Description string
	Placeholder string
	Lang        string

	// Actions the element accepts. The terminal offers no others.
	Actions       []ActionName
	CustomActions []CustomAction

	Selected State
	Checked  State
	Expanded State
	Pressed  State

	// HasPopup is what the element opens, such as a menu for a button that opens
	// one. Expanded says whether that's open now.
	HasPopup Popup

	// Orientation is which way the element runs, if that isn't the usual way for
	// its role. It tells people which arrow keys to press. A `slider`, `tablist`,
	// `toolbar`, `menubar` and `separator` are usually horizontal. A `scrollbar`,
	// `listbox`, `menu` and `tree` are usually vertical, and a `radiogroup` has
	// no usual way. Other roles can't have it (§7.3).
	Orientation Orientation

	Busy bool
	// Disabled says that the element can't be used now. Only for a `button`,
	// `link`, `checkbox`, `switch`, `radio`, `radiogroup`, `textbox`,
	// `searchbox`, `combobox`, `listbox`, `option`, `slider`, `spinbutton`,
	// `scrollbar`, `menu`, `menubar`, `menuitem`, `menuitemcheckbox`,
	// `menuitemradio`, `tablist`, `tab`, `tree`, `treeitem`, `grid`, `row`,
	// `gridcell`, `columnheader`, `rowheader`, `group`, `toolbar`, or a
	// `separator` that can have the focus (§7.3).
	Disabled bool
	// Required says that the element has to be filled in. Only for a `checkbox`,
	// `switch`, `radiogroup`, `textbox`, `searchbox`, `combobox`, `listbox`,
	// `tree`, `spinbutton`, `gridcell`, `columnheader` or `rowheader` (§7.3). A
	// choice between radio buttons is required as a whole, so set it on the
	// `radiogroup` and not on each `radio`.
	Required bool
	Invalid  bool
	// Secret marks a secret, such as a password. Its value is never sent (§12.3).
	Secret          bool
	Multiline       bool
	Multiselectable bool
	ReadOnly        bool

	Num, Min, Max, Step *float64

	// Pos is 1-based. Size may be more than the elements present, for long
	// lists that only include what's on screen.
	Pos, Size  int
	Level      int
	Rows, Cols int
	// Row and Col are 0-based.
	Row, Col *int

	Live      Live
	Selection *Selection
	Bounds    *Bounds

	// Keys of other elements in the tree.
	LabelledBy       []string
	DescribedBy      []string
	Controls         []string
	ActiveDescendant string

	Children []*Element
}

// Region is the part of the screen an inline program draws in: Rows rows, of
// which the cursor is on row Cursor once a frame is drawn (§7.5). Bounds are
// relative to the region's top row.
type Region struct {
	Rows int `json:"rows"`
	// Cursor is 0-based. Nil means the last row, Rows - 1, which is where most
	// inline programs leave it.
	Cursor *int `json:"cursor,omitempty"`
}

// Presentation says what the tree does to the terminal's text (§11.3).
type Presentation uint8

const (
	// PresentationReplace makes the tree stand in for the cells. The default.
	PresentationReplace Presentation = iota
	// PresentationSupplement adds the tree to the cells.
	PresentationSupplement
)

var presentationNames = [...]string{
	PresentationReplace:    "replace",
	PresentationSupplement: "supplement",
}

// String is the presentation's name in the protocol.
func (p Presentation) String() string { return nameOf(presentationNames[:], p, "Presentation") }

// MarshalText writes the presentation's name in the protocol.
func (p Presentation) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

// UnmarshalText reads what MarshalText writes.
func (p *Presentation) UnmarshalText(text []byte) (err error) {
	*p, err = named[Presentation](presentationNames[:], string(text), "Presentation")
	return err
}

// Tree is a program's whole interface, as it is on screen now.
type Tree struct {
	Root *Element
	// Focus is the key of the element the user's attention is on. Empty, or
	// missing from the tree, means the root.
	Focus        string
	Presentation Presentation
	// Region is nil for fullscreen programs.
	Region *Region
}

// ActionName is one of the standard actions (§9.1). The zero value isn't one.
type ActionName uint8

// The first twelve are in the order of the numbers that terminals send for them,
// from 1.
const (
	ActionClick ActionName = iota + 1
	ActionFocus
	ActionExpand
	ActionCollapse
	ActionIncrement
	ActionDecrement
	ActionScrollIntoView
	ActionScrollUp
	ActionScrollDown
	ActionShowContextMenu
	ActionDismiss
	ActionCustom
	ActionSetValue
	ActionSetSelection
)

var actionNames = [...]string{
	ActionClick:           "click",
	ActionFocus:           "focus",
	ActionExpand:          "expand",
	ActionCollapse:        "collapse",
	ActionIncrement:       "increment",
	ActionDecrement:       "decrement",
	ActionScrollIntoView:  "scroll_into_view",
	ActionScrollUp:        "scroll_up",
	ActionScrollDown:      "scroll_down",
	ActionShowContextMenu: "show_context_menu",
	ActionDismiss:         "dismiss",
	ActionCustom:          "custom",
	ActionSetValue:        "set_value",
	ActionSetSelection:    "set_selection",
}

// String is the action's name in the protocol.
func (a ActionName) String() string { return nameOf(actionNames[:], a, "ActionName") }

// MarshalText writes the action's name in the protocol.
func (a ActionName) MarshalText() ([]byte, error) { return []byte(a.String()), nil }

// UnmarshalText reads what MarshalText writes.
func (a *ActionName) UnmarshalText(text []byte) (err error) {
	*a, err = named[ActionName](actionNames[:], string(text), "ActionName")
	return err
}

// Action is something a consumer asked the program to do.
type Action struct {
	// Key is the key of the element to act on.
	Key  string
	Name ActionName
	// CustomID is set for ActionCustom.
	CustomID int
	// Value or Num is set for ActionSetValue, depending on the element. Value has
	// no control characters, except for line breaks and tabs if the element is
	// multiline.
	Value string
	Num   *float64
	// Selection is set for ActionSetSelection.
	Selection Selection
}

// ConnectList connects a text field to the list that it filters (§7.10), and
// gives the key to use as the tree's Focus.
//
// The list is nil while it isn't showing. current is the key of the item that
// Enter would choose, or empty. atItem is whether the user went to that item,
// such as with the arrow keys. It has to be false again as soon as a key edits
// the text or moves the caret, because screen readers only echo typing while the
// field has the focus.
//
// This sets the field's Controls and ActiveDescendant, and Expanded if it's a
// combobox. An item that isn't in the list doesn't count. The field and the list
// need keys.
func (e *Element) ConnectList(list *Element, current string, atItem bool) string {
	if e.Role == RoleCombobox {
		e.Expanded = StateOf(list != nil)
	}
	e.Controls, e.ActiveDescendant = nil, ""
	if list == nil {
		return e.Key
	}
	if list.Key != "" {
		e.Controls = []string{list.Key}
	}
	if current == "" || !list.shows(current) {
		return e.Key
	}
	if atItem {
		return current
	}
	e.ActiveDescendant = current
	return e.Key
}

// shows is whether something inside has the key.
func (e *Element) shows(key string) bool {
	return slices.ContainsFunc(e.Children, func(child *Element) bool {
		return child != nil && (child.Key == key || child.shows(key))
	})
}
