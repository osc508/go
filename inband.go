package osc508

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	modeTrees       = 2508
	modeActions     = 2509
	modeTextActions = 2510
)

// ErrNotConnected means there's no terminal to send to: it hasn't said that it
// supports the protocol.
var ErrNotConnected = errors.New("osc508: not connected")

// Query asks whether the terminal supports OSC 508 (§6.1).
const Query = "\x1b[?2508$p"

// fence is a question every terminal answers, so that no answer to the one
// before it means no (§6.1).
const fence = "\x1b[c"

// InBand carries messages as escape sequences on the terminal the program is
// drawing to (§3). The program owns the terminal's input, so it passes what it
// reads to [InBand.Feed].
//
// Terminals only send forms that input parsers skip, and text actions, which
// are OSC, only if TextActions is set. Feed doesn't remove anything from the
// input: a program whose parser doesn't skip them needs to.
type InBand struct {
	// TextActions says the program's input parser skips OSC sequences it
	// doesn't know. If not, text actions aren't asked for.
	TextActions bool
	// SkipQuery says that the program has asked whether the terminal supports
	// the protocol itself, and been told that it does. Start then connects
	// without asking again.
	SkipQuery bool
	// SkipFence leaves out the Device Attributes request after the query, for
	// programs that send one themselves straight after Start.
	SkipFence bool
	// SkipDrain leaves draining to the program, for one that reads and drops
	// the terminal's last messages itself when a session ends (§6.6).
	SkipDrain bool

	out io.Writer

	mu      sync.Mutex
	events  func(Event)
	scanner scanner
	state   inBandState
	chunk   int
	group   int
	// decided is closed once the terminal has answered, or failed to.
	decided chan struct{}
	// draining is closed when the terminal answers the fence that Drain sent.
	draining chan struct{}
}

type inBandState uint8

const (
	inBandIdle inBandState = iota
	inBandAsked
	inBandSupported
	inBandUnsupported
	inBandClosed
)

// NewInBand makes a transport that writes to out. Each message is one Write,
// so out has to keep its writes whole among the program's own.
func NewInBand(out io.Writer) *InBand {
	return &InBand{out: out, chunk: minimumCapabilities().Chunk, decided: make(chan struct{})}
}

// Start asks the terminal whether it supports the protocol, unless SkipQuery is
// set.
func (b *InBand) Start(events func(Event)) {
	b.mu.Lock()
	if b.state != inBandIdle {
		b.mu.Unlock()
		return
	}
	b.events = events
	if b.SkipQuery {
		b.state = inBandSupported
		close(b.decided)
		b.mu.Unlock()
		events(Event{Kind: EventConnected})
		return
	}
	b.state = inBandAsked
	query := Query
	if !b.SkipFence {
		query += fence
	}
	b.mu.Unlock()
	_, _ = io.WriteString(b.out, query)
}

// Feed looks for the terminal's messages in the program's input, which can be
// split anywhere. It can be called before Start.
func (b *InBand) Feed(input []byte) {
	b.mu.Lock()
	var events []Event
	for _, seq := range b.scanner.scan(input) {
		if event, ok := b.receive(seq); ok {
			events = append(events, event)
		}
	}
	handler := b.events
	b.mu.Unlock()
	for _, event := range events {
		handler(event)
	}
}

func (b *InBand) receive(seq sequence) (Event, bool) {
	if b.draining != nil && seq.isDeviceAttributes() {
		close(b.draining)
		b.draining = nil
		return Event{}, false
	}
	if b.state == inBandAsked {
		switch status, ok := seq.mode(modeTrees); {
		case ok && (status == 1 || status == 2):
			b.state = inBandSupported
			close(b.decided)
			return Event{Kind: EventConnected}, true
		case ok, seq.isDeviceAttributes():
			b.state = inBandUnsupported
			close(b.decided)
		}
		return Event{}, false
	}
	if b.state != inBandSupported {
		return Event{}, false
	}
	event, ok := seq.event()
	if ok && event.Kind == EventCapabilities {
		b.chunk = event.Capabilities.Chunk
	}
	return event, ok
}

// Supported reports whether the terminal has said yes. Wait for Decided
// before taking no for an answer.
func (b *InBand) Supported() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state == inBandSupported
}

// Decided is closed once the terminal has answered.
func (b *InBand) Decided() <-chan struct{} {
	return b.decided
}

func (b *InBand) Send(m Message) error {
	b.mu.Lock()
	if b.state != inBandSupported {
		b.mu.Unlock()
		return ErrNotConnected
	}
	b.group = (b.group + 1) & 0x7fffffff
	data, err := m.sequences(b.group, b.chunk, b.TextActions)
	b.mu.Unlock()
	if err != nil {
		return err
	}
	// Not locked: the terminal's answer can come back through Feed first.
	_, err = b.out.Write(data)
	return err
}

// Drain waits until the terminal has sent everything it's going to send for
// the session, so that none of it reaches whatever reads the terminal next
// (§6.6). Call it after disabling, and keep passing input to Feed meanwhile:
// it sends a Device Attributes request, and returns when Feed has seen the
// answer, or after timeout. If the support query hasn't been answered yet, it
// waits for that answer instead.
func (b *InBand) Drain(timeout time.Duration) {
	b.mu.Lock()
	if b.SkipDrain {
		b.mu.Unlock()
		return
	}
	var wait chan struct{}
	switch b.state {
	case inBandAsked:
		wait = b.decided
		b.mu.Unlock()
	case inBandSupported:
		wait = make(chan struct{})
		b.draining = wait
		b.mu.Unlock()
		defer func() {
			b.mu.Lock()
			if b.draining == wait {
				b.draining = nil
			}
			b.mu.Unlock()
		}()
		if _, err := io.WriteString(b.out, fence); err != nil {
			return
		}
	default:
		b.mu.Unlock()
		return
	}
	select {
	case <-wait:
	case <-time.After(timeout):
	}
}

func (b *InBand) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == inBandAsked {
		close(b.decided)
	}
	b.state = inBandClosed
	return nil
}

// sequences is the message as escape sequences no longer than chunk (§3.3).
func (m Message) sequences(group, chunk int, textActions bool) ([]byte, error) {
	switch m.Kind {
	case MessageEnable:
		// The action modes are reset by the first, so they come after it.
		out := fmt.Sprintf("\x1b[?%dh", modeTrees)
		if m.Actions {
			out += fmt.Sprintf("\x1b[?%dh", modeActions)
		}
		if m.TextActions && textActions {
			out += fmt.Sprintf("\x1b[?%dh", modeTextActions)
		}
		return []byte(out), nil
	case MessageDisable:
		return fmt.Appendf(nil, "\x1b[?%dl", modeTrees), nil
	case MessageClear:
		return []byte("\x1b]508;t=clear\x1b\\"), nil
	}

	params := "t=update"
	if m.Kind == MessageAnnounce {
		params = "t=announce"
	} else if m.Full {
		params += ":f=1"
	}
	payload := base64.RawStdEncoding.EncodeToString(m.JSON)
	wrap := func(out *bytes.Buffer, params, payload string) {
		out.WriteString("\x1b]508;" + params + ";" + payload + "\x1b\\")
	}
	var out bytes.Buffer
	const frame = len("\x1b]508;;\x1b\\")
	if frame+len(params)+len(payload) <= chunk {
		wrap(&out, params, payload)
		return out.Bytes(), nil
	}
	// Every chunk carries the group id i and its index n, counting from 0 (§3.3).
	params += ":i=" + strconv.Itoa(group)
	room := chunk - frame - len(params) - len(":n=4294967295:m=1")
	if room <= 0 {
		return nil, ErrTooLarge
	}
	for n := 0; ; n++ {
		indexed := params + ":n=" + strconv.Itoa(n)
		if len(payload) <= room {
			wrap(&out, indexed, payload)
			return out.Bytes(), nil
		}
		wrap(&out, indexed+":m=1", payload[:room])
		payload = payload[room:]
	}
}

// sequence is a CSI or OSC sequence from the terminal.
type sequence struct {
	osc   bool
	body  string // parameters and intermediates, or everything after ESC ]
	final byte   // CSI only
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
func (s sequence) event() (Event, bool) {
	if s.osc {
		return s.textAction()
	}
	body, ok := strings.CutPrefix(s.body, "?508;")
	if !ok || s.final != 'y' {
		return Event{}, false
	}
	var p []int
	for _, field := range strings.Split(body, ";") {
		n, err := strconv.ParseUint(field, 10, 31)
		if err != nil {
			return Event{}, false
		}
		p = append(p, int(n))
	}
	switch {
	case p[0] == 1 && len(p) >= 6:
		return Event{Kind: EventCapabilities, Capabilities: capabilities(p[1], p[2], p[3], p[4], p[5])}, true
	case p[0] == 2:
		return Event{Kind: EventDemand, Resync: len(p) > 1 && p[1] == 1}, true
	case p[0] == 3:
		return Event{Kind: EventIdle}, true
	case p[0] == 4 && len(p) >= 4 && p[1] <= 0xffff && p[2] <= 0xffff && p[3] >= 1 && p[3] <= len(numericActions):
		event := Event{Kind: EventAction, Node: uint32(p[1])<<16 | uint32(p[2]), Action: Action{Name: numericActions[p[3]-1]}}
		if event.Action.Name == Custom {
			if len(p) < 5 {
				return Event{}, false
			}
			event.Action.CustomID = p[4]
		}
		return event, true
	}
	return Event{}, false
}

func (s sequence) textAction() (Event, bool) {
	body, ok := strings.CutPrefix(s.body, "508;")
	if !ok {
		return Event{}, false
	}
	params, payload, _ := strings.Cut(body, ";")
	var kind, do string
	var id uint64
	for _, pair := range strings.Split(params, ":") {
		key, value, _ := strings.Cut(pair, "=")
		switch key {
		case "t":
			kind = value
		case "do":
			do = value
		case "node":
			id, _ = strconv.ParseUint(value, 10, 32)
		}
	}
	if kind != "action" || id == 0 || (do != string(SetValue) && do != string(SetSelection)) {
		return Event{}, false
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(payload, "="))
	var data actionData
	if err != nil || json.Unmarshal(raw, &data) != nil {
		return Event{}, false
	}
	return Event{Kind: EventAction, Node: uint32(id), Action: data.action(ActionName(do))}, true
}

// scanner finds CSI and OSC sequences in input that arrives in pieces.
type scanner struct {
	state scanState
	body  []byte
	// tooLong drops the sequence being read.
	tooLong bool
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

func (s *scanner) scan(input []byte) []sequence {
	var found []sequence
	finish := func(osc bool, final byte) {
		if !s.tooLong {
			found = append(found, sequence{osc, string(s.body), final})
		}
		s.state = scanText
	}
	for _, b := range input {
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
	return found
}

// begin handles the byte after an ESC.
func (s *scanner) begin(b byte) {
	s.body, s.tooLong = s.body[:0], false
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
	ID     int      `json:"id"`
	Value  string   `json:"value"`
	Num    *float64 `json:"num"`
	Anchor int      `json:"anchor"`
	Focus  int      `json:"focus"`
}

func (d actionData) action(name ActionName) Action {
	return Action{Name: name, CustomID: d.ID, Value: d.Value, Num: d.Num, Selection: Selection{d.Anchor, d.Focus}}
}
