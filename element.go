package osc508

import "encoding/json"

// Role says what an element is. Roles are ARIA's (§7.6).
type Role string

const (
	RoleGeneric   Role = "generic"
	RoleGroup     Role = "group"
	RoleRegion    Role = "region"
	RoleHeading   Role = "heading"
	RoleParagraph Role = "paragraph"
	RoleText      Role = "text"
	RoleSeparator Role = "separator"
	RoleToolbar   Role = "toolbar"
	RoleDocument  Role = "document"
	RoleLog       Role = "log"
	RoleStatus    Role = "status"
	RoleAlert     Role = "alert"
	RoleTimer     Role = "timer"
	RoleFigure    Role = "figure"
	RoleImage     Role = "image"
	RoleNote      Role = "note"
	RoleCode      Role = "code"
	RoleTerminal  Role = "terminal"

	RoleButton      Role = "button"
	RoleLink        Role = "link"
	RoleCheckbox    Role = "checkbox"
	RoleRadio       Role = "radio"
	RoleRadioGroup  Role = "radiogroup"
	RoleSwitch      Role = "switch"
	RoleTextbox     Role = "textbox"
	RoleSearchbox   Role = "searchbox"
	RoleCombobox    Role = "combobox"
	RoleSlider      Role = "slider"
	RoleSpinButton  Role = "spinbutton"
	RoleProgressBar Role = "progressbar"
	RoleMeter       Role = "meter"
	RoleScrollbar   Role = "scrollbar"

	RoleList             Role = "list"
	RoleListItem         Role = "listitem"
	RoleListbox          Role = "listbox"
	RoleOption           Role = "option"
	RoleMenu             Role = "menu"
	RoleMenuBar          Role = "menubar"
	RoleMenuItem         Role = "menuitem"
	RoleMenuItemCheckbox Role = "menuitemcheckbox"
	RoleMenuItemRadio    Role = "menuitemradio"
	RoleTabList          Role = "tablist"
	RoleTab              Role = "tab"
	RoleTabPanel         Role = "tabpanel"
	RoleTree             Role = "tree"
	RoleTreeItem         Role = "treeitem"
	RoleTable            Role = "table"
	RoleGrid             Role = "grid"
	RoleRow              Role = "row"
	RoleRowGroup         Role = "rowgroup"
	RoleCell             Role = "cell"
	RoleGridCell         Role = "gridcell"
	RoleColumnHeader     Role = "columnheader"
	RoleRowHeader        Role = "rowheader"

	RoleDialog      Role = "dialog"
	RoleAlertDialog Role = "alertdialog"
	RoleTooltip     Role = "tooltip"
)

// State is a true or false that can also be left out, which is what the zero
// value does. "Not selected" and "can't be selected" are different things.
type State uint8

const (
	Unset State = iota
	False
	True
	// Mixed is for Checked only.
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

// Live says how changes to an element are announced (§7.4).
type Live string

const (
	LiveOff       Live = "off"
	LivePolite    Live = "polite"
	LiveAssertive Live = "assertive"
)

// Priority says how soon an announcement is spoken.
type Priority string

const (
	// PriorityPolite waits until the screen reader has finished speaking. The
	// default.
	PriorityPolite Priority = "polite"
	// PriorityAssertive interrupts.
	PriorityAssertive Priority = "assertive"
)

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

// Bounds is a rectangle of cells, relative to the program's region: the whole
// screen for a fullscreen program. Terminals use it to show what a screen reader
// is reading, so give it to the focused element and to those that take actions.
type Bounds struct {
	Col, Row, Cols, Rows int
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
	// searchbox, and an element with a Selection or with ActionSetValue and no
	// Num. A combobox that the user types in needs one of those, or the terminal
	// takes it for one that only opens a menu.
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

	Busy     bool
	Disabled bool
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
type Presentation string

const (
	// PresentationReplace makes the tree stand in for the cells. The default.
	PresentationReplace Presentation = "replace"
	// PresentationSupplement adds the tree to the cells.
	PresentationSupplement Presentation = "supplement"
)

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

// ActionName is one of the standard actions (§9.1).
type ActionName string

const (
	ActionClick           ActionName = "click"
	ActionFocus           ActionName = "focus"
	ActionExpand          ActionName = "expand"
	ActionCollapse        ActionName = "collapse"
	ActionIncrement       ActionName = "increment"
	ActionDecrement       ActionName = "decrement"
	ActionScrollIntoView  ActionName = "scroll_into_view"
	ActionScrollUp        ActionName = "scroll_up"
	ActionScrollDown      ActionName = "scroll_down"
	ActionShowContextMenu ActionName = "show_context_menu"
	ActionDismiss         ActionName = "dismiss"
	ActionCustom          ActionName = "custom"
	ActionSetValue        ActionName = "set_value"
	ActionSetSelection    ActionName = "set_selection"
)

// numericActions are the actions terminals send as numbers, from 1 (§9.1).
var numericActions = [...]ActionName{
	ActionClick, ActionFocus, ActionExpand, ActionCollapse, ActionIncrement, ActionDecrement,
	ActionScrollIntoView, ActionScrollUp, ActionScrollDown, ActionShowContextMenu, ActionDismiss, ActionCustom,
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
