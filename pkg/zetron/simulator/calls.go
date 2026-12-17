package simulator

import (
	"fmt"
	"strconv"
	"time"

	"github.com/automax/backend/pkg/zetron/messages"
)

// CallSpec describes a simulated incoming call.
type CallSpec struct {
	CLI       string  `json:"cli"`       // caller number / radio id
	CND       string  `json:"cnd"`       // called number
	Protocol  string  `json:"protocol"`  // CallData category, e.g. Phone, PeiTetra, P25CSSI (default Phone)
	Emergency bool    `json:"emergency"` // emergency alarm + emergency priority
	Line      string  `json:"line"`
	Group     string  `json:"group"`
	Console   int     `json:"console"` // console the call is presented to (default the simulator's)
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Message   string  `json:"message"` // short message text (optional)
}

type call struct {
	ref      string
	spec     CallSpec
	version  int
	state    messages.Enum
	created  time.Time
	answered time.Time
}

// Protocol codes from ICD 025-9626 Table 9, keyed by CallData category.
var protocolCodes = map[string]string{
	"P25DFSI": "1#P25DFSI", "P25CSSI": "2#P25CSSI", "PeiTetra": "3#PeiTetra", "Phone": "4#BasicPhone",
	"TrunkedPhone": "5#TrunkedPhone", "Radio": "6#BasicRadio", "DMR": "11#DMR", "MotoTRBO": "19#MotoTRBO",
}

// StartCall emits a new call (State Ringing) and returns its reference.
func (s *Server) StartCall(spec CallSpec) (string, error) {
	if spec.CLI == "" {
		return "", fmt.Errorf("simulator: cli is required")
	}
	if spec.Protocol == "" {
		spec.Protocol = "Phone"
	}
	if _, ok := protocolCodes[spec.Protocol]; !ok {
		return "", fmt.Errorf("simulator: protocol %q not simulated", spec.Protocol)
	}
	if spec.Console == 0 {
		spec.Console = s.opts.ConsoleNumber
	}
	s.mu.Lock()
	s.callSeq++
	now := time.Now().In(s.opts.TimeZone)
	c := &call{
		ref:     fmt.Sprintf("[%d]SIM|Rack-1(%s)%d", s.opts.AcomID, now.Format("20060102150405"), s.callSeq),
		spec:    spec,
		state:   messages.Enum{Code: messages.StateRinging, Text: "Ringing"},
		created: now,
	}
	s.calls[c.ref] = c
	s.mu.Unlock()
	s.emitCall(c)
	return c.ref, nil
}

// AnswerCall marks a call answered by the console.
func (s *Server) AnswerCall(ref string) error {
	return s.updateCall(ref, messages.Enum{Code: messages.StateAnswered, Text: "Answered"})
}

// EndCall marks a call ended and forgets it.
func (s *Server) EndCall(ref string) error {
	err := s.updateCall(ref, messages.Enum{Code: messages.StateEnded, Text: "Ended"})
	if err == nil {
		s.mu.Lock()
		delete(s.calls, ref)
		s.mu.Unlock()
	}
	return err
}

// MissCall marks a call missed (not answered) and forgets it.
func (s *Server) MissCall(ref string) error {
	err := s.updateCall(ref, messages.Enum{Code: messages.StateMissed, Text: "Missed"})
	if err == nil {
		s.mu.Lock()
		delete(s.calls, ref)
		s.mu.Unlock()
	}
	return err
}

// ActiveCalls lists the references of calls not yet ended.
func (s *Server) ActiveCalls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.calls))
	for ref := range s.calls {
		out = append(out, ref)
	}
	return out
}

func (s *Server) updateCall(ref string, state messages.Enum) error {
	s.mu.Lock()
	c, ok := s.calls[ref]
	if ok {
		c.version++
		c.state = state
		if state.Code == messages.StateAnswered {
			c.answered = time.Now().In(s.opts.TimeZone)
		}
	}
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("simulator: unknown call %q", ref)
	}
	s.emitCall(c)
	return nil
}

func (s *Server) emitCall(c *call) {
	s.mu.Lock()
	sp, ver, state, created, answered := c.spec, c.version, c.state, c.created, c.answered
	s.mu.Unlock()

	f := func(t, v string) messages.FieldData { return messages.FieldData{FieldType: t, Value: v} }
	now := time.Now().In(s.opts.TimeZone)
	fields := []messages.FieldData{
		f(messages.FieldVersion, strconv.Itoa(ver)),
		f(messages.FieldCreateTime, created.Format(messages.CallDataTimeLayout)),
		f(messages.FieldLastUpdateTime, now.Format(messages.CallDataTimeLayout)),
		f(messages.FieldCLI, sp.CLI),
		f(messages.FieldDirection, "0#In"),
		f(messages.FieldProtocol, protocolCodes[sp.Protocol]),
		f(messages.FieldState, state.String()),
		f(messages.FieldConsoleNumber, strconv.Itoa(sp.Console)),
	}
	if sp.Emergency {
		fields = append(fields, f(messages.FieldPriority, "2#Emergency"), f(messages.FieldMode, "1#Emergency"),
			f(messages.FieldCallType, "1#EmergencyAlarm"))
	} else {
		ct := "11#PhoneCall"
		if sp.Protocol != "Phone" && sp.Protocol != "TrunkedPhone" {
			ct = "6#IndividualCall"
		}
		fields = append(fields, f(messages.FieldPriority, "1#Normal"), f(messages.FieldMode, "0#Normal"), f(messages.FieldCallType, ct))
	}
	if sp.CND != "" {
		fields = append(fields, f(messages.FieldCND, sp.CND))
	}
	if sp.Line != "" {
		fields = append(fields, f(messages.FieldLine, sp.Line))
	}
	if sp.Group != "" {
		fields = append(fields, f(messages.FieldGroup, sp.Group))
	}
	if sp.Message != "" {
		fields = append(fields, f(messages.FieldPeiTetraSMS, sp.Message))
	}
	if sp.Latitude != 0 || sp.Longitude != 0 {
		// UNCONFIRMED exact text; the ICD documents "Location-'Latitude'/'Longitude'".
		fields = append(fields, f(messages.FieldCallLocation, fmt.Sprintf("Location-'%.6f'/'%.6f'", sp.Latitude, sp.Longitude)))
	}
	if !answered.IsZero() {
		fields = append(fields, f(messages.FieldAnsweredTime, answered.Format(messages.CallDataTimeLayout)),
			f(messages.FieldCallHandler, "Console "+strconv.Itoa(sp.Console)))
	}

	m := &messages.CadMessage{}
	m.Header.Resource.ID, m.Header.Resource.Category = sp.Line, sp.Protocol
	m.Message.Name = messages.EventCallData
	m.Message.CallData = &messages.CallData{Reference: c.ref, Fields: fields}
	s.Emit(m)
}
