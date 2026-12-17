package messages

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Messages exchanged with NMS / Surveyor (ICD 025-9626 Rev K).

// Event message names.
const (
	EventCli               = "Cli"
	EventLineAction        = "LineAction"
	EventGlobalPatchAction = "GlobalPatchAction"
	EventRadioData         = "RadioData" // not provided after ASB30.2
	EventPTT               = "PTT"
	EventCallData          = "CallData"
)

// CategoryAll subscribes to every category of a message.
const CategoryAll = "All"

// validCategories per message name (ICD 025-9626 Table 1). "All" is always valid.
var validCategories = map[string][]string{
	EventCli:               {"Phone", "Radio", "TalkGroup"},
	EventLineAction:        {"Phone", "Radio", "TalkGroup"},
	EventGlobalPatchAction: {"GlobalPatch"},
	EventPTT:               {"P25CSSI"},
	EventRadioData:         {"P25CSSI"},
	EventCallData: {"PeiTetra", "P25CSSI", "P25DFSI", "Phone", "TrunkedPhone", "Radio", "SelcallRtt",
		"Catcom", "ConsoleIntercom", "TaitNetMPT", "DMR", "MotoTRBO", "MDC1200", "GeStar", "XTL5000",
		"SelcallAniRadio", "TetraRohillTIG", "TRHI", "DigitalIO"},
}

// Subscription is one <Message name="" category="" resources=""/> entry.
type Subscription struct {
	Name      string `xml:"name,attr"`
	Category  string `xml:"category,attr"`
	Resources string `xml:"resources,attr,omitempty"` // e.g. "1-4,10"; not for PTT/CallData
}

// MessageRequest starts (or replaces) the CAD's subscription. Surveyor keeps
// only the latest MessageRequest per session.
type MessageRequest struct {
	XMLName xml.Name `xml:"MessageRequest"`
	Meta
	Messages []Subscription `xml:"Message"`
}

func (m *MessageRequest) Validate() error {
	if len(m.Messages) == 0 {
		return invalid("MessageRequest", "Message", "at least one is required")
	}
	for _, s := range m.Messages {
		cats, ok := validCategories[s.Name]
		if !ok {
			return invalid("MessageRequest", "name", fmt.Sprintf("%q is not a known message", s.Name))
		}
		if s.Category != CategoryAll && !slices.ContainsFunc(cats, func(c string) bool { return strings.EqualFold(c, s.Category) }) {
			return invalid("MessageRequest", "category", fmt.Sprintf("%q is not valid for %s", s.Category, s.Name))
		}
		if s.Resources != "" {
			if s.Name == EventPTT || s.Name == EventCallData {
				return invalid("MessageRequest", "resources", "is not supported for "+s.Name)
			}
			if strings.Trim(s.Resources, "0123456789,-") != "" {
				return invalid("MessageRequest", "resources", "may only contain digits, dash and comma")
			}
			if _, err := ParseIDList(s.Resources); err != nil {
				return invalid("MessageRequest", "resources", err.Error())
			}
		}
	}
	return nil
}

// Matches reports whether the subscription covers an event (simulator use).
func (s Subscription) Matches(name, category, resourceID string) bool {
	if !strings.EqualFold(s.Name, name) {
		return false
	}
	if s.Category != CategoryAll && !strings.EqualFold(s.Category, category) {
		return false
	}
	if s.Resources == "" {
		return true
	}
	id, err := strconv.Atoi(resourceID)
	return err == nil && InIDList(s.Resources, id)
}

// ─── CadMessage ──────────────────────────────────────────────────────────────

// CadMessage is an event pushed by Surveyor. No acknowledgement is sent.
type CadMessage struct {
	XMLName xml.Name  `xml:"CadMessage"`
	Header  CadHeader `xml:"Header"`
	Message CadBody   `xml:"Message"`
}

// CadHeader is the common header of every CadMessage.
type CadHeader struct {
	Acom struct {
		ID   int    `xml:"id,attr"`
		Name string `xml:"name,attr"`
	} `xml:"Acom"`
	Resource struct {
		ID       string `xml:"id,attr"`
		Category string `xml:"category,attr"`
	} `xml:"Resource"`
	EventTime string `xml:"EventTime"` // YYYY-MM-DDTHH:MM:SS, no time zone
}

// CadBody holds exactly one element matching Name.
type CadBody struct {
	Name              string             `xml:"name,attr"`
	Cli               *Cli               `xml:"Cli"`
	LineAction        *LineAction        `xml:"LineAction"`
	GlobalPatchAction *GlobalPatchAction `xml:"GlobalPatchAction"`
	RadioData         *RadioData         `xml:"RadioData"`
	PTT               *PTT               `xml:"PTT"`
	CallData          *CallData          `xml:"CallData"`
}

// Cli is a calling line identity event.
type Cli struct {
	Number      string `xml:"number,attr"`
	Type        string `xml:"type,attr"`        // UNKNOWN | PHONE | SELCAL | TALKERID
	ConsoleList string `xml:"consoleList,attr"` // SELCAL: consoles that selected/monitored
}

// LineAction is an action on a line.
type LineAction struct {
	Action     string `xml:"action,attr"` // Select, Release, Conference, Monitor, MonitorRelease, GlobalPatch, GlobalPatchRelease, Patch, PatchRelease, Hold
	ActionData string `xml:"actionData,attr"`
	Console    string `xml:"console,attr"`
}

// GlobalPatchAction is a console joining or leaving a global patch.
type GlobalPatchAction struct {
	Action     string `xml:"action,attr"`     // Select, Release, Monitor, MonitorRelease
	ActionData string `xml:"actionData,attr"` // interface: MS1, HS, AP, MS2..MS8
	Console    string `xml:"console,attr"`
}

// RadioData is data received from a mobile radio (only up to ASB30.2).
type RadioData struct {
	Type         string `xml:"type,attr"` // Status | RTT | ERTT
	RadioUnitID  string `xml:"radioUnitId,attr"`
	TalkGroupID  string `xml:"talkGroupId,attr"`
	UserStatus   string `xml:"userStatus,attr"`
	MobileStatus string `xml:"mobileStatus,attr"`
}

// PTT is a push-to-talk event.
type PTT struct {
	Type          string `xml:"type,attr"` // Group | Individual
	SourceID      string `xml:"sourceId,attr"`
	DestinationID string `xml:"destinationId,attr"`
	Direction     string `xml:"direction,attr"` // Incoming | Outgoing
	PttType       string `xml:"pttType,attr"`   // Start | End
	Talkgroups    string `xml:"talkgroups,attr"`
}

// TalkgroupList splits the semicolon-separated supergroup talkgroups.
func (p *PTT) TalkgroupList() []string {
	var out []string
	for _, t := range strings.Split(p.Talkgroups, ";") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// CallData is a call created or updated in the Acom. Reference identifies the
// call across updates; Version increases with each update.
type CallData struct {
	Reference string      `xml:"reference,attr"`
	Fields    []FieldData `xml:"FieldData"`
}

// FieldData is one <FieldData fieldType="..">value</FieldData>.
type FieldData struct {
	FieldType string `xml:"fieldType,attr"`
	Value     string `xml:",chardata"`
}

// CallData field types (ICD 025-9626 Table 9).
const (
	FieldVersion         = "Version"
	FieldCreateTime      = "CreateTime"
	FieldPriority        = "Priority"
	FieldDirection       = "Direction"
	FieldMode            = "Mode"
	FieldOverflow        = "Overflow"
	FieldProtocol        = "Protocol"
	FieldCallType        = "CallType"
	FieldState           = "State"
	FieldLastUpdateTime  = "LastUpdateTime"
	FieldCLI             = "CLI"
	FieldCND             = "CND"
	FieldShortMessage    = "ShortMessage"
	FieldStatus          = "Status"
	FieldInhibit         = "Inhibit"
	FieldAnsweredTime    = "AnsweredTime"
	FieldPeiTetraSMS     = "PeiTetraSMS"
	FieldFullMessage     = "FullMessage"
	FieldGroup           = "Group"
	FieldRequestCounter  = "RequestCounter"
	FieldLastPttTime     = "LastPttTime"
	FieldCallHandler     = "CallHandler"
	FieldConsoleNumber   = "ConsoleNumber"
	FieldStatusMessage   = "StatusMessage"
	FieldSite            = "Site"
	FieldExpectedEndTime = "ExpectedEndTime"
	FieldChannel         = "Channel"
	FieldLine            = "Line"
	FieldIoState         = "IoState"
	FieldCallLocation    = "CallLocation"
)

// CallData State codes.
const (
	StatePending      = 0
	StateFailed       = 1
	StateUnanswered   = 2
	StateAnswered     = 3
	StateEnded        = 4
	StateMissed       = 5
	StateTerminated   = 6
	StateRinging      = 13
	StateAborted      = 17
	StateEndedNetwork = 18
)

// CallType codes used for alerting.
const (
	CallTypeEmergencyAlarm = 1
	CallTypePhoneCall      = 11
)

// Field returns the trimmed value of a field and whether it was present.
func (c *CallData) Field(name string) (string, bool) {
	for i := len(c.Fields) - 1; i >= 0; i-- { // last one wins
		if strings.EqualFold(c.Fields[i].FieldType, name) {
			return strings.TrimSpace(c.Fields[i].Value), true
		}
	}
	return "", false
}

// Enum is a "code#Text" field value such as "2#Emergency".
type Enum struct {
	Code int
	Text string
}

func (e Enum) String() string { return strconv.Itoa(e.Code) + "#" + e.Text }

// ParseEnum parses "code#Text". A bare integer (no "#") is accepted too.
func ParseEnum(s string) (Enum, error) {
	code, text, _ := strings.Cut(strings.TrimSpace(s), "#")
	n, err := strconv.Atoi(code)
	if err != nil {
		return Enum{}, fmt.Errorf("zetron: bad enum value %q", s)
	}
	return Enum{Code: n, Text: text}, nil
}

// EnumField parses an enumeration field; ok is false when the field is absent.
func (c *CallData) EnumField(name string) (e Enum, ok bool, err error) {
	v, ok := c.Field(name)
	if !ok || v == "" {
		return Enum{}, false, nil
	}
	e, err = ParseEnum(v)
	return e, err == nil, err
}

// IntField parses an integer field (Version, RequestCounter, ConsoleNumber).
func (c *CallData) IntField(name string) (n int, ok bool, err error) {
	v, ok := c.Field(name)
	if !ok || v == "" {
		return 0, false, nil
	}
	n, err = strconv.Atoi(v)
	return n, err == nil, err
}

// CallDataTimeLayout is "dd-MMM-yyyy HH:mm:ss zzz", e.g. 19-Mar-2014 07:17:34 +10:00.
const CallDataTimeLayout = "02-Jan-2006 15:04:05 -07:00"

// TimeField parses a date field (CreateTime, LastUpdateTime, AnsweredTime, ...).
func (c *CallData) TimeField(name string) (t time.Time, ok bool, err error) {
	v, ok := c.Field(name)
	if !ok || v == "" {
		return time.Time{}, false, nil
	}
	for _, layout := range []string{CallDataTimeLayout, "02-Jan-2006 15:04:05 -0700", "02-Jan-2006 15:04:05"} {
		if t, err = time.Parse(layout, v); err == nil {
			return t, true, nil
		}
	}
	return time.Time{}, false, fmt.Errorf("zetron: bad %s %q", name, v)
}

// Location is a CallLocation position.
type Location struct {
	Latitude  float64
	Longitude float64
}

// LocationField parses CallLocation, documented as "Location-'Latitude'/'Longitude'".
// UNCONFIRMED: the exact text (quotes, signs) has not been seen; both
// "Location-24.71/46.67" and "Location-'24.71'/'46.67'" are accepted.
func (c *CallData) LocationField() (loc Location, ok bool, err error) {
	v, ok := c.Field(FieldCallLocation)
	if !ok || v == "" {
		return Location{}, false, nil
	}
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "Location-"), "Location:"))
	lat, lng, found := strings.Cut(s, "/")
	if !found {
		return Location{}, false, fmt.Errorf("zetron: bad CallLocation %q", v)
	}
	unq := func(x string) string { return strings.Trim(strings.TrimSpace(x), `'"`) }
	if loc.Latitude, err = strconv.ParseFloat(unq(lat), 64); err != nil {
		return Location{}, false, fmt.Errorf("zetron: bad CallLocation latitude %q", v)
	}
	if loc.Longitude, err = strconv.ParseFloat(unq(lng), 64); err != nil {
		return Location{}, false, fmt.Errorf("zetron: bad CallLocation longitude %q", v)
	}
	if loc.Latitude < -90 || loc.Latitude > 90 || loc.Longitude < -180 || loc.Longitude > 180 {
		return Location{}, false, fmt.Errorf("zetron: CallLocation out of range %q", v)
	}
	return loc, true, nil
}

// EventTimeLayout is the CadMessage header time format (no time zone).
const EventTimeLayout = "2006-01-02T15:04:05"

// Time parses the header EventTime in loc (the Acom's local time zone).
func (h *CadHeader) Time(loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	return time.ParseInLocation(EventTimeLayout, strings.TrimSpace(h.EventTime), loc)
}

// ParseCadMessage parses a CadMessage and checks that its body matches its name.
func ParseCadMessage(s string) (*CadMessage, error) {
	var m CadMessage
	if err := Unmarshal(s, &m); err != nil {
		return nil, fmt.Errorf("zetron: bad CadMessage: %w", err)
	}
	b := m.Message
	present := map[string]bool{
		EventCli: b.Cli != nil, EventLineAction: b.LineAction != nil, EventGlobalPatchAction: b.GlobalPatchAction != nil,
		EventRadioData: b.RadioData != nil, EventPTT: b.PTT != nil, EventCallData: b.CallData != nil,
	}
	for name, ok := range present {
		if ok && strings.EqualFold(name, b.Name) {
			return &m, nil
		}
	}
	return &m, fmt.Errorf("%w: CadMessage name %q has no matching element", ErrUnknownMessage, b.Name)
}
