package messages

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

// radioMsg is the common shape of the messages that carry a network element:
// <Root radioUnitId=".." [monitorTime=".."]><Network ...>..</Network>[<data/>]</Root>.
type radioMsg struct {
	Meta
	RadioUnitID string
	MonitorTime int
	Network     Network
	Data        DataPayload
	hasNetwork  bool
}

func (r *radioMsg) decode(d *xml.Decoder, start xml.StartElement) error {
	for _, a := range start.Attr {
		switch a.Name.Local {
		case "id":
			r.ID = a.Value
		case "requester":
			r.Requester = a.Value
		case "radioUnitId":
			r.RadioUnitID = strings.TrimSpace(a.Value)
		case "monitorTime":
			n, err := strconv.Atoi(strings.TrimSpace(a.Value))
			if err != nil {
				return fmt.Errorf("zetron: monitorTime %q: %w", a.Value, err)
			}
			r.MonitorTime = n
		}
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "data" {
				if err := d.DecodeElement(&r.Data, &t); err != nil {
					return err
				}
				r.Data.Value = strings.TrimSpace(r.Data.Value)
				continue
			}
			if r.hasNetwork {
				return fmt.Errorf("zetron: %s has more than one network element", start.Name.Local)
			}
			if err := d.DecodeElement(&r.Network, &t); err != nil {
				return err
			}
			r.hasNetwork = true
		case xml.EndElement:
			return nil
		}
	}
}

func (m *CallRadio) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var r radioMsg
	if err := r.decode(d, start); err != nil {
		return err
	}
	m.Meta, m.RadioUnitID, m.Network = r.Meta, r.RadioUnitID, r.Network
	return nil
}

func (m *EndRadioCall) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var r radioMsg
	if err := r.decode(d, start); err != nil {
		return err
	}
	m.Meta, m.RadioUnitID, m.Network = r.Meta, r.RadioUnitID, r.Network
	return nil
}

func (m *MonitorRadio) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var r radioMsg
	if err := r.decode(d, start); err != nil {
		return err
	}
	m.Meta, m.RadioUnitID, m.MonitorTime, m.Network = r.Meta, r.RadioUnitID, r.MonitorTime, r.Network
	return nil
}

func (m *SendDataMessage) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var r radioMsg
	if err := r.decode(d, start); err != nil {
		return err
	}
	m.Meta, m.RadioUnitID, m.Network, m.Data = r.Meta, r.RadioUnitID, r.Network, r.Data
	return nil
}

// newRequest maps a root element name to an empty request value.
var newRequest = map[string]func() Request{
	"DialPhone":                     func() Request { return &DialPhone{} },
	"DialSelcal":                    func() Request { return &DialSelcal{} },
	"CallRadio":                     func() Request { return &CallRadio{} },
	"EndRadioCall":                  func() Request { return &EndRadioCall{} },
	"MonitorRadio":                  func() Request { return &MonitorRadio{} },
	"SendDataMessage":               func() Request { return &SendDataMessage{} },
	"SelectLine":                    func() Request { return &SelectLine{} },
	"DeselectLine":                  func() Request { return &DeselectLine{} },
	"SelectTalkgroup":               func() Request { return &SelectTalkgroup{} },
	"DeselectTalkgroup":             func() Request { return &DeselectTalkgroup{} },
	"ChangeTalkgroup":               func() Request { return &ChangeTalkgroup{} },
	"SetRadioChannel":               func() Request { return &SetRadioChannel{} },
	"InstantPage":                   func() Request { return &InstantPage{} },
	"AddLineToPatch":                func() Request { return &AddLineToPatch{} },
	"AddToPatch":                    func() Request { return &AddLineToPatch{} },
	"RemoveLineFromPatch":           func() Request { return &RemoveLineFromPatch{} },
	"AddTalkgroupToPatch":           func() Request { return &AddTalkgroupToPatch{} },
	"RemoveTalkgroupFromPatch":      func() Request { return &RemoveTalkgroupFromPatch{} },
	"AddLineToConference":           func() Request { return &AddLineToConference{} },
	"RemoveLineFromConference":      func() Request { return &RemoveLineFromConference{} },
	"AddTalkgroupToConference":      func() Request { return &AddTalkgroupToConference{} },
	"RemoveTalkgroupFromConference": func() Request { return &RemoveTalkgroupFromConference{} },
	"JoinConference":                func() Request { return &JoinConference{} },
	"LeaveConference":               func() Request { return &LeaveConference{} },
	"ConsoleLogOn":                  func() Request { return &ConsoleLogOn{} },
	"ConsoleLogOff":                 func() Request { return &ConsoleLogOff{} },
	"ConsoleStatus":                 func() Request { return &ConsoleStatus{} },
	"Ptt":                           func() Request { return &Ptt{} },
	"MessageRequest":                func() Request { return &MessageRequest{} },
}

// DecodeRequest parses a request sent by a CAD (used by the simulator). It
// returns the root element name with the request; an unknown root returns
// ErrUnknownMessage.
func DecodeRequest(s string) (string, Request, error) {
	name, _, err := Root(s)
	if err != nil {
		return "", nil, err
	}
	mk, ok := newRequest[name]
	if !ok {
		return name, nil, fmt.Errorf("%w %q", ErrUnknownMessage, name)
	}
	req := mk()
	if err := Unmarshal(s, req); err != nil {
		return name, nil, fmt.Errorf("zetron: %s: %w", name, err)
	}
	return name, req, nil
}

// ParseIDList parses "1,2,4-6,100" into [1 2 4 5 6 100].
func ParseIDList(s string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(strings.TrimSpace(lo))
		if err != nil {
			return nil, fmt.Errorf("zetron: bad id %q", part)
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(strings.TrimSpace(hi)); err != nil || b < a {
				return nil, fmt.Errorf("zetron: bad id range %q", part)
			}
			if b-a > 10000 {
				return nil, fmt.Errorf("zetron: id range %q too large", part)
			}
		}
		for i := a; i <= b; i++ {
			out = append(out, i)
		}
	}
	return out, nil
}

// InIDList reports whether id is in a resources filter such as "1-4,10".
// An empty list matches everything.
func InIDList(list string, id int) bool {
	if strings.TrimSpace(list) == "" {
		return true
	}
	ids, err := ParseIDList(list)
	if err != nil {
		return false
	}
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}
