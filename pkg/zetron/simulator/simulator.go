// Package simulator imitates the two Zetron CAD services over raw TCP:
// Acom Console Software (ICD 025-9595, default port 22025) and NMS/Surveyor
// (ICD 025-9626, default port 30203). It is for development, automated tests
// and demos only; behaviour the ICDs leave open is marked UNCONFIRMED.
package simulator

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/automax/backend/pkg/zetron/frame"
	"github.com/automax/backend/pkg/zetron/messages"
)

// Options configure the simulator.
type Options struct {
	Encoding      frame.Encoding
	ConsoleNumber int           // console this ACS endpoint represents (default 1)
	AcomID        int           // header Acom id (default 3)
	AcomName      string        // header Acom name (default "Simulated Acom")
	OnlineDelay   time.Duration // ConsoleLogOn -> "online" delay (real consoles: minutes)
	RequireOnline bool          // refuse commands until the console is online
	EchoIDs       *bool         // echo the request id on replies (default true)
	ReplyDelay    time.Duration // artificial delay before each reply
	TimeZone      *time.Location
	Logger        *slog.Logger
}

// Server runs the simulated console and Surveyor.
type Server struct {
	opts Options

	mu         sync.Mutex
	loggedOn   bool
	logOnName  string
	onlineAt   time.Time
	selected   map[string]bool // radio lines
	talkgroups map[string]bool
	patches    map[int][]string
	conference int
	failNext   map[string]*messages.Fault
	calls      map[string]*call
	callSeq    int
	acsConns   map[*peer]bool
	nmsConns   map[*peer]bool
	log        []LogEntry
	logSeq     int

	listeners []net.Listener
	wg        sync.WaitGroup
}

type peer struct {
	conn   net.Conn
	writer *frame.Writer
	wmu    sync.Mutex
	subs   []messages.Subscription
}

func (p *peer) send(xml string) error {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return p.writer.WriteMessage(xml)
}

// LogEntry records one message the simulator received or sent.
type LogEntry struct {
	Seq       int       `json:"seq"`
	Time      time.Time `json:"time"`
	Service   string    `json:"service"` // acs | nms
	Direction string    `json:"direction"`
	Root      string    `json:"root"`
	XML       string    `json:"xml"`
	Result    string    `json:"result,omitempty"`
}

// New creates a simulator.
func New(opts Options) *Server {
	if opts.ConsoleNumber == 0 {
		opts.ConsoleNumber = 1
	}
	if opts.AcomID == 0 {
		opts.AcomID = 3
	}
	if opts.AcomName == "" {
		opts.AcomName = "Simulated Acom"
	}
	if opts.EchoIDs == nil {
		t := true
		opts.EchoIDs = &t
	}
	if opts.TimeZone == nil {
		opts.TimeZone = time.UTC
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	return &Server{
		opts: opts, selected: map[string]bool{}, talkgroups: map[string]bool{}, patches: map[int][]string{},
		failNext: map[string]*messages.Fault{}, calls: map[string]*call{},
		acsConns: map[*peer]bool{}, nmsConns: map[*peer]bool{},
	}
}

// Listen opens the console and Surveyor listeners ("127.0.0.1:0" picks a free
// port) and serves them until ctx is done or Close is called.
func (s *Server) Listen(ctx context.Context, acsAddr, nmsAddr string) (acs, nms net.Addr, err error) {
	la, err := net.Listen("tcp", acsAddr)
	if err != nil {
		return nil, nil, err
	}
	ln, err := net.Listen("tcp", nmsAddr)
	if err != nil {
		la.Close()
		return nil, nil, err
	}
	s.listeners = []net.Listener{la, ln}
	s.serve(ctx, la, s.handleACS)
	s.serve(ctx, ln, s.handleNMS)
	go func() { <-ctx.Done(); s.Close() }()
	return la.Addr(), ln.Addr(), nil
}

// Close stops listening and drops every connection.
func (s *Server) Close() {
	for _, l := range s.listeners {
		_ = l.Close()
	}
	s.mu.Lock()
	for p := range s.acsConns {
		_ = p.conn.Close()
	}
	for p := range s.nmsConns {
		_ = p.conn.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// DropConnections closes every client connection but keeps listening, to
// test reconnection.
func (s *Server) DropConnections() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.acsConns {
		_ = p.conn.Close()
	}
	for p := range s.nmsConns {
		_ = p.conn.Close()
	}
}

func (s *Server) serve(ctx context.Context, l net.Listener, handle func(context.Context, *peer)) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			p := &peer{conn: c, writer: frame.NewWriter(c, s.opts.Encoding)}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				defer c.Close()
				handle(ctx, p)
			}()
		}
	}()
}

var passwordRe = regexp.MustCompile(`(?s)<password>.*?</password>`)

func (s *Server) record(service, dir, root, xml, result string) {
	xml = passwordRe.ReplaceAllString(xml, "<password>***</password>")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logSeq++
	s.log = append(s.log, LogEntry{Seq: s.logSeq, Time: time.Now(), Service: service, Direction: dir, Root: root, XML: xml, Result: result})
	if len(s.log) > 500 {
		s.log = s.log[len(s.log)-500:]
	}
	if dir == "in" {
		s.opts.Logger.Info("received "+root, "service", service, "result", result, "xml", xml)
	}
}

// Log returns entries with Seq greater than after.
func (s *Server) Log(after int) []LogEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []LogEntry
	for _, e := range s.log {
		if e.Seq > after {
			out = append(out, e)
		}
	}
	return out
}

// FailNext makes the next request with this root name return a FaultResponse.
func (s *Server) FailNext(root, faultType, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failNext[root] = &messages.Fault{Type: faultType, Message: message}
}

// ─── Replies ─────────────────────────────────────────────────────────────────

func (s *Server) replyID(id string) string {
	if !*s.opts.EchoIDs {
		return ""
	}
	return id
}

func successXML(id string) string {
	b, _ := xml.Marshal(messages.SuccessResponse{Meta: messages.Meta{ID: id}})
	return string(b)
}

func faultXML(id, typ, msg string) string {
	b, _ := xml.Marshal(messages.FaultResponse{Meta: messages.Meta{ID: id},
		Exception: &messages.Exception{Type: typ, Message: msg}})
	return string(b)
}

// ─── Acom Console Software ───────────────────────────────────────────────────

func (s *Server) handleACS(ctx context.Context, p *peer) {
	s.mu.Lock()
	s.acsConns[p] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.acsConns, p); s.mu.Unlock() }()

	r := frame.NewReader(p.conn, s.opts.Encoding, 0)
	for ctx.Err() == nil {
		msg, err := r.ReadMessage()
		if err != nil {
			return
		}
		if msg == "" {
			continue
		}
		if s.opts.ReplyDelay > 0 {
			time.Sleep(s.opts.ReplyDelay)
		}
		reply, root, result := s.consoleReply(msg)
		s.record("acs", "in", root, msg, result)
		if err := p.send(reply); err != nil {
			return
		}
		s.record("acs", "out", rootOf(reply), reply, "")
	}
}

func rootOf(x string) string { n, _, _ := messages.Root(x); return n }

// consoleReply applies a console command and returns the reply XML.
func (s *Server) consoleReply(msg string) (reply, root, result string) {
	root, id, _ := messages.Root(msg)
	id = s.replyID(id)
	name, req, err := messages.DecodeRequest(msg)
	if err != nil {
		if errors.Is(err, messages.ErrUnknownMessage) {
			return faultXML(id, "System.InvalidOperationException", "The requested operation is not supported."), root, "unknown message"
		}
		return faultXML(id, "System.ArgumentException", "Input data has invalid format."), root, "malformed: " + err.Error()
	}
	if name == "MessageRequest" {
		return faultXML(id, "System.InvalidOperationException", "MessageRequest is a Surveyor message."), root, "wrong service"
	}
	if err := req.Validate(); err != nil {
		return faultXML(id, "System.ArgumentException", err.Error()), root, "invalid: " + err.Error()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.failNext[name]; f != nil {
		delete(s.failNext, name)
		return faultXML(id, f.Type, f.Message), root, "forced fault"
	}
	online := s.loggedOn && !time.Now().Before(s.onlineAt)
	if s.opts.RequireOnline && !online && name != "ConsoleLogOn" && name != "ConsoleStatus" {
		return faultXML(id, "System.InvalidOperationException", "Console is offline."), root, "offline"
	}

	switch m := req.(type) {
	case *messages.ConsoleLogOn:
		s.loggedOn, s.logOnName, s.onlineAt = true, m.LogOnName, time.Now().Add(s.opts.OnlineDelay)
	case *messages.ConsoleLogOff:
		s.loggedOn, s.selected, s.talkgroups = false, map[string]bool{}, map[string]bool{}
	case *messages.ConsoleStatus:
		return s.statusXML(id, online), root, "status " + map[bool]string{true: "online", false: "offline"}[online]
	case *messages.SelectLine:
		s.selected[m.Line] = true
		s.lineActionLocked(m.Line, "Select", "")
	case *messages.DeselectLine:
		delete(s.selected, m.Line)
		s.lineActionLocked(m.Line, "Release", "")
	case *messages.SelectTalkgroup:
		s.talkgroups[m.TalkgroupID] = true
	case *messages.DeselectTalkgroup:
		delete(s.talkgroups, m.TalkgroupID)
	case *messages.AddLineToPatch:
		s.patches[m.PatchID] = append(s.patches[m.PatchID], "line:"+m.Line)
		s.lineActionLocked(m.Line, "Patch", strconv.Itoa(m.PatchID))
	case *messages.AddTalkgroupToPatch:
		s.patches[m.PatchID] = append(s.patches[m.PatchID], "tg:"+m.TalkgroupID)
	case *messages.JoinConference:
		s.conference = m.ConferenceID
	case *messages.LeaveConference:
		s.conference = 0
	case *messages.AddLineToConference:
		if s.conference != m.ConferenceID {
			return faultXML(id, "System.InvalidOperationException", "Console is not in the requested conference."), root, "not in conference"
		}
	case *messages.AddTalkgroupToConference:
		if s.conference != m.ConferenceID {
			return faultXML(id, "System.InvalidOperationException", "Console is not in the requested conference."), root, "not in conference"
		}
	case *messages.SendDataMessage:
		// Station alarm (Automax 1/2 style): show who would have received it.
		return successXML(id), root, fmt.Sprintf("success: %s %q to radio %s on %s line %s (%s)",
			m.Data.Type, m.Data.Value, m.RadioUnitID, m.Network.Kind, m.Network.Line, m.Network.Priority)
	}
	return successXML(id), root, "success"
}

func (s *Server) statusXML(id string, online bool) string {
	var st messages.StatusResponse
	st.ID = id
	st.ConsoleStatus.Status = map[bool]string{true: "online", false: "offline"}[online]
	var lines []int
	for l := range s.selected {
		if n, err := strconv.Atoi(l); err == nil {
			lines = append(lines, n)
		}
	}
	if len(lines) > 0 {
		slices.Sort(lines)
		parts := make([]string, len(lines))
		for i, n := range lines {
			parts[i] = strconv.Itoa(n)
		}
		st.ConsoleStatus.Selected = []messages.TypedList{{Type: "radio", Value: strings.Join(parts, ",")}}
	}
	b, _ := xml.Marshal(st)
	return string(b)
}

// SendUnsolicitedFault sends a FaultResponse with no request id to every
// console connection (as on a PTT override).
func (s *Server) SendUnsolicitedFault(typ, msg string) {
	x := faultXML("", typ, msg)
	s.mu.Lock()
	peers := make([]*peer, 0, len(s.acsConns))
	for p := range s.acsConns {
		peers = append(peers, p)
	}
	s.mu.Unlock()
	for _, p := range peers {
		_ = p.send(x)
	}
	s.record("acs", "out", "FaultResponse", x, "unsolicited")
}

// ConsoleOnline reports the simulated console state.
func (s *Server) ConsoleOnline() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loggedOn && !time.Now().Before(s.onlineAt)
}

// ─── NMS / Surveyor ──────────────────────────────────────────────────────────

func (s *Server) handleNMS(ctx context.Context, p *peer) {
	s.mu.Lock()
	s.nmsConns[p] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.nmsConns, p); s.mu.Unlock() }()

	r := frame.NewReader(p.conn, s.opts.Encoding, 0)
	for ctx.Err() == nil {
		msg, err := r.ReadMessage()
		if err != nil {
			return
		}
		if msg == "" {
			continue
		}
		root, id, _ := messages.Root(msg)
		id = s.replyID(id)
		var reply, result string
		name, req, err := messages.DecodeRequest(msg)
		switch {
		case err != nil || name != "MessageRequest":
			reply, result = faultXML(id, "System.InvalidOperationException", "Only MessageRequest is accepted."), "rejected"
		default:
			if verr := req.Validate(); verr != nil {
				reply, result = faultXML(id, "System.ArgumentException", verr.Error()), "invalid: "+verr.Error()
			} else {
				// Each MessageRequest replaces the previous one (ICD 025-9626).
				s.mu.Lock()
				p.subs = req.(*messages.MessageRequest).Messages
				s.mu.Unlock()
				reply, result = successXML(id), fmt.Sprintf("subscribed to %d message types", len(p.subs))
			}
		}
		s.record("nms", "in", root, msg, result)
		if err := p.send(reply); err != nil {
			return
		}
	}
}

// Subscribers returns how many Surveyor connections have subscribed.
// ConsoleClients is the number of CAD systems (e.g. Automax) connected to the
// console port.
func (s *Server) ConsoleClients() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.acsConns)
}

func (s *Server) Subscribers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for p := range s.nmsConns {
		if len(p.subs) > 0 {
			n++
		}
	}
	return n
}

// Emit sends a CadMessage to every subscribed Surveyor connection whose
// subscription matches; it returns how many received it.
func (s *Server) Emit(m *messages.CadMessage) int {
	if m.Header.Acom.ID == 0 {
		m.Header.Acom.ID, m.Header.Acom.Name = s.opts.AcomID, s.opts.AcomName
	}
	if m.Header.EventTime == "" {
		m.Header.EventTime = time.Now().In(s.opts.TimeZone).Format(messages.EventTimeLayout)
	}
	b, err := xml.Marshal(m)
	if err != nil {
		return 0
	}
	x := string(b)
	s.mu.Lock()
	var targets []*peer
	for p := range s.nmsConns {
		for _, sub := range p.subs {
			if sub.Matches(m.Message.Name, m.Header.Resource.Category, m.Header.Resource.ID) {
				targets = append(targets, p)
				break
			}
		}
	}
	s.mu.Unlock()
	sent := 0
	for _, p := range targets {
		if p.send(x) == nil {
			sent++
		}
	}
	s.record("nms", "out", "CadMessage/"+m.Message.Name, x, fmt.Sprintf("sent to %d", sent))
	return sent
}

func (s *Server) lineActionLocked(line, action, data string) {
	m := &messages.CadMessage{}
	m.Header.Resource.ID, m.Header.Resource.Category = line, "Radio"
	m.Message.Name = messages.EventLineAction
	m.Message.LineAction = &messages.LineAction{Action: action, ActionData: data, Console: strconv.Itoa(s.opts.ConsoleNumber)}
	go s.Emit(m) // s.mu is held by the caller
}

// EmitCli sends a Cli event.
func (s *Server) EmitCli(resourceID, category, number, typ string) int {
	m := &messages.CadMessage{}
	m.Header.Resource.ID, m.Header.Resource.Category = resourceID, category
	m.Message.Name = messages.EventCli
	m.Message.Cli = &messages.Cli{Number: number, Type: typ, ConsoleList: strconv.Itoa(s.opts.ConsoleNumber)}
	return s.Emit(m)
}

// EmitPTT sends a PTT event (category P25CSSI, as in the ICD).
func (s *Server) EmitPTT(p messages.PTT) int {
	m := &messages.CadMessage{}
	m.Header.Resource.Category = "P25CSSI"
	m.Message.Name = messages.EventPTT
	m.Message.PTT = &p
	return s.Emit(m)
}
