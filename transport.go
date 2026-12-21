package osc508

// Transport carries messages to and from the terminal. A [Client] calls its
// methods; programs only construct one.
type Transport interface {
	// Start begins looking for a terminal, and returns at once. Events come
	// one at a time, on a goroutine of the transport's own.
	Start(events func(Event))
	// Send passes on a message. It must not wait for the terminal to read it.
	Send(Message) error
	// Close sends what's waiting and stops. No events come after it returns.
	Close() error
}

// Message is something for the terminal (§4).
type Message struct {
	Kind MessageKind
	// Enable's flags.
	Actions, TextActions bool
	// JSON is an update's or announcement's payload.
	JSON []byte
	// Full says whether an update is a full one.
	Full bool
}

type MessageKind uint8

const (
	MessageEnable MessageKind = iota
	MessageDisable
	MessageUpdate
	MessageClear
	MessageAnnounce
)

// Event is something from the terminal, or about the connection to it (§5).
type Event struct {
	Kind EventKind
	// Capabilities is set for EventCapabilities.
	Capabilities Capabilities
	// Node and Action are set for EventAction. Action.Key is empty: only the
	// client knows which element a node is.
	Node   uint32
	Action Action
	// Resync is set for an EventDemand sent because the terminal rejected an
	// update, rather than because a consumer started wanting trees (§5).
	Resync bool
}

type EventKind uint8

const (
	// EventConnected means a terminal that speaks the protocol is there, and
	// doesn't know about this program yet.
	EventConnected EventKind = iota
	// EventDisconnected means it's gone, and its session with it.
	EventDisconnected
	EventCapabilities
	EventDemand
	EventIdle
	EventAction
)
