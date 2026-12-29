package osc508

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// modeTrees is the DEC private mode of a session.
const modeTrees = 2508

// query asks whether the terminal supports the protocol (§6.1).
const query = "\x1b[?2508$p"

// fence is a question every terminal answers, so that no answer to the one
// before it means no (§6.1), and its answer to this one comes last (§6.6).
const fence = "\x1b[c"

// clearTree says that there's no tree right now (§4). key is the session's, or
// empty.
func clearTree(key string) string {
	return "\x1b]508;" + withKey("t=clear", key) + "\x1b\\"
}

// withKey adds the session key to a sequence's parameters, if there is one
// (§6.2).
func withKey(params, key string) string {
	if key == "" {
		return params
	}
	return params + ":k=" + key
}

// disable ends a session.
const disable = "\x1b[?2508l"

// enable starts a session. The action modes are reset by the first, so they come
// after it (§6.2).
func enable(actions, textActions bool) string {
	out := "\x1b[?2508h"
	if actions {
		out += "\x1b[?2509h"
	}
	if textActions {
		out += "\x1b[?2510h"
	}
	return out
}

// sequences is a message as escape sequences no longer than the terminal takes
// (§3.3), each with the session key.
func sequences(params string, data []byte, group int, limits capabilities) []byte {
	params = withKey(params, limits.key)
	chunk := limits.chunk
	payload := base64.RawStdEncoding.EncodeToString(data)
	var out bytes.Buffer
	wrap := func(params, payload string) {
		out.WriteString("\x1b]508;" + params + ";" + payload + "\x1b\\")
	}
	const frame = len("\x1b]508;;\x1b\\")
	if frame+len(params)+len(payload) <= chunk {
		wrap(params, payload)
		return out.Bytes()
	}
	// Every chunk carries the group id i and its index n, counting from 0.
	params += ":i=" + strconv.Itoa(group)
	room := chunk - frame - len(params) - len(":n=4294967295:m=1")
	for n := 0; ; n++ {
		indexed := params + ":n=" + strconv.Itoa(n)
		if len(payload) <= room {
			wrap(indexed, payload)
			return out.Bytes()
		}
		wrap(indexed+":m=1", payload[:room])
		payload = payload[room:]
	}
}

// event is one of the terminal's messages (§5, §9.3).
type event struct {
	kind eventKind
	// capabilities is set for eventCapabilities.
	capabilities capabilities
	// node and action are set for eventAction. Only the client knows which
	// element a node is, so action.Key is empty.
	node   uint32
	action Action
	// resync is set for an eventDemand sent because the terminal rejected an
	// update, rather than because a consumer started wanting trees (§5).
	resync bool
}

type eventKind uint8

const (
	eventCapabilities eventKind = iota
	eventDemand
	eventIdle
	eventAction
)

// sequence is a CSI or OSC sequence from the terminal.
type sequence struct {
	osc   bool
	body  string // parameters and intermediates, or everything after ESC ]
	final byte   // CSI only
	// start and end are where it is in the input it ended in. start is negative
	// if it began in an earlier one.
	start, end int
}

// own reports whether it's the protocol's, whatever revision it's from.
func (s sequence) own() bool {
	if s.osc {
		return strings.HasPrefix(s.body, "508;")
	}
	_, report := s.mode(modeTrees)
	return report || s.final == 'y' && strings.HasPrefix(s.body, "?508;")
}

// mode reads a report on a DEC private mode: CSI ? mode ; status $ y.
func (s sequence) mode(mode int) (status int, ok bool) {
	body, ok := strings.CutPrefix(s.body, "?"+strconv.Itoa(mode)+";")
	if !ok || s.osc || s.final != 'y' {
		return 0, false
	}
	body, ok = strings.CutSuffix(body, "$")
	if !ok {
		return 0, false
	}
	status, err := strconv.Atoi(body)
	return status, err == nil
}

func (s sequence) isDeviceAttributes() bool {
	return !s.osc && s.final == 'c' && strings.HasPrefix(s.body, "?")
}

// event reads the terminal's messages (§5, §9.3).
func (s sequence) event() (event, bool) {
	if s.osc {
		return s.textAction()
	}
	body, ok := strings.CutPrefix(s.body, "?508;")
	if !ok || s.final != 'y' {
		return event{}, false
	}
	var p []int
	for _, field := range strings.Split(body, ";") {
		if field == "" {
			field = "0" // an empty parameter is 0
		}
		n, err := strconv.ParseUint(field, 10, 31)
		if err != nil {
			return event{}, false
		}
		p = append(p, int(n))
	}
	switch {
	case p[0] == 1 && len(p) >= 6:
		c := newCapabilities(p[2], p[3], p[4])
		c.key = sessionKey(p[6:])
		return event{kind: eventCapabilities, capabilities: c}, true
	case p[0] == 2:
		return event{kind: eventDemand, resync: len(p) > 1 && p[1] == 1}, true
	case p[0] == 3:
		return event{kind: eventIdle}, true
	case p[0] == 4 && len(p) >= 4 && p[1] <= 0xffff && p[2] <= 0xffff && p[3] >= 1 && p[3] <= int(ActionCustom):
		e := event{kind: eventAction, node: uint32(p[1])<<16 | uint32(p[2]), action: Action{Name: ActionName(p[3])}}
		if e.node == 0 {
			return event{}, false
		}
		if e.action.Name == ActionCustom {
			if len(p) < 5 || p[4] == 0 {
				return event{}, false
			}
			e.action.CustomID = p[4]
		}
		return e, true
	}
	return event{}, false
}

// textAction reads a text action. It has to come in one piece, as every known
// terminal sends it.
func (s sequence) textAction() (event, bool) {
	body, ok := strings.CutPrefix(s.body, "508;")
	if !ok {
		return event{}, false
	}
	params, payload, _ := strings.Cut(body, ";")
	var kind, do string
	var id uint64
	// Whether this is the first chunk and the last, and so all of them (§3.3).
	first, last := true, true
	for _, pair := range strings.Split(params, ":") {
		key, value, _ := strings.Cut(pair, "=")
		switch key {
		case "t":
			kind = value
		case "do":
			do = value
		case "node":
			id = 0
			if n, err := strconv.ParseUint(value, 10, 32); err == nil {
				id = n
			}
		case "n":
			first = value == "0"
		case "m":
			last = value != "1"
		}
	}
	if kind != "action" || id == 0 || !first || !last {
		return event{}, false
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(payload, "="))
	var data actionData
	if err != nil || !utf8.Valid(raw) || halfSurrogate(raw) || json.Unmarshal(raw, &data) != nil {
		return event{}, false
	}
	name, err := named[ActionName](actionNames[:], do, "ActionName")
	if err != nil {
		return event{}, false
	}
	action, ok := data.action(name)
	return event{kind: eventAction, node: uint32(id), action: action}, ok
}

// scanner finds CSI and OSC sequences in input that arrives in pieces.
type scanner struct {
	state scanState
	body  []byte
	// tooLong drops the sequence being read.
	tooLong bool
	// start is where the sequence began in the current input, and escape where
	// the last ESC was. They're negative if that was in an earlier one.
	start, escape int
}

type scanState uint8

const (
	scanText scanState = iota
	scanEscape
	scanCSI
	scanOSC
	scanOSCEscape
)

// maxInbound is the longest sequence worth keeping: a set_value with the
// longest value there can be, in base64 and with every byte escaped.
const maxInbound = 6*maxValue*4/3 + 256

// scan returns the sequences that end in the input, and whether the input was
// nothing but the protocol's.
func (s *scanner) scan(input []byte) (found []sequence, own bool) {
	s.start, s.escape = -1, -1
	covered := 0
	for i, b := range input {
		finish := func(osc bool, final byte) {
			s.state = scanText
			if s.tooLong {
				return
			}
			seq := sequence{osc: osc, body: string(s.body), final: final, start: s.start, end: i + 1}
			found = append(found, seq)
			if seq.start == covered && seq.own() {
				covered = seq.end
			}
		}
		if b == 0x1b {
			s.escape = i
		}
		switch s.state {
		case scanText:
			if b == 0x1b {
				s.state = scanEscape
			}
		case scanEscape:
			s.begin(b)
		case scanCSI:
			switch {
			case b == 0x1b:
				s.state = scanEscape
			case b >= 0x20 && b <= 0x3f:
				s.add(b)
			case b >= 0x40 && b <= 0x7e:
				finish(false, b)
			default:
				s.state = scanText
			}
		case scanOSC:
			switch b {
			case 0x07:
				finish(true, 0)
			case 0x1b:
				s.state = scanOSCEscape
			default:
				s.add(b)
			}
		case scanOSCEscape:
			if b == '\\' {
				finish(true, 0)
			} else {
				s.begin(b)
			}
		}
	}
	return found, len(input) > 0 && covered == len(input)
}

// begin handles the byte after an ESC.
func (s *scanner) begin(b byte) {
	s.body, s.tooLong = s.body[:0], false
	if b != 0x1b {
		s.start = s.escape
	}
	switch b {
	case '[':
		s.state = scanCSI
	case ']':
		s.state = scanOSC
	case 0x1b:
		s.state = scanEscape
	default:
		s.state = scanText
	}
}

func (s *scanner) add(b byte) {
	if len(s.body) >= maxInbound {
		s.tooLong = true
		return
	}
	s.body = append(s.body, b)
}

// actionData is what goes with an action that isn't just a name.
type actionData struct {
	Value  *string  `json:"value"`
	Num    *float64 `json:"num"`
	Anchor *float64 `json:"anchor"`
	Focus  *float64 `json:"focus"`
}

// action is false if what the action needs is missing.
func (d actionData) action(name ActionName) (Action, bool) {
	a := Action{Name: name}
	switch {
	case name == ActionSetValue && d.Value != nil:
		a.Value = *d.Value
	case name == ActionSetValue && d.Num != nil:
		a.Num = d.Num
	case name == ActionSetSelection && isOffset(d.Anchor) && isOffset(d.Focus):
		a.Selection = Selection{int(*d.Anchor), int(*d.Focus)}
	default:
		return Action{}, false
	}
	return a, true
}

// isOffset reports whether a number is whole and from 0, however it's written:
// 2.0 is, and 1.5 isn't (§8.6).
func isOffset(f *float64) bool {
	return f != nil && *f >= 0 && *f <= math.MaxInt32 && *f == math.Trunc(*f)
}

// halfSurrogate reports whether JSON has an escape for one half of a surrogate
// pair without the other. That isn't text, but json.Unmarshal replaces it.
func halfSurrogate(data []byte) bool {
	unit := func(at int) rune {
		if len(data) < at+6 || data[at] != '\\' || data[at+1] != 'u' {
			return -1
		}
		n, err := strconv.ParseUint(string(data[at+2:at+6]), 16, 16)
		if err != nil {
			return -1
		}
		return rune(n)
	}
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		if r := unit(i); r >= 0 && utf16.IsSurrogate(r) {
			if utf16.DecodeRune(r, unit(i+6)) == utf8.RuneError {
				return true
			}
			i += 6
		}
		i++ // what's escaped
	}
	return false
}
