package messages

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
)

// Messages the CAD sends to Acom Console Software (ICD 025-9595 Rev L).

// NetworkKind is the radio network element name used inside CallRadio,
// EndRadioCall, SendDataMessage, MonitorRadio and ChangeTalkgroup.
type NetworkKind string

const (
	NetP25DFSI  NetworkKind = "P25dfsi"
	NetP25CSSI  NetworkKind = "P25cssi"
	NetMPT1327  NetworkKind = "Mpt1327"
	NetDMR      NetworkKind = "DMR"
	NetXTL      NetworkKind = "XTL"
	NetMDC1200  NetworkKind = "Mdc1200"
	NetTETRA    NetworkKind = "TETRA"
	NetMOTOTRBO NetworkKind = "MOTOTRBO"
)

// Call priorities.
const (
	PriorityNormal     = "normal"
	PriorityEmergency  = "emergency"
	PriorityPreEmptive = "preEmptive"
)

// Network selects the radio network and its options. Only the fields the ICD
// allows for the network and message are written; Validate rejects the rest.
type Network struct {
	Kind           NetworkKind
	Line           string // ACOM line (required for most networks)
	LineList       string // TETRA CallRadio only: line range or line-group name
	Priority       string // normal | emergency | preEmptive (per network)
	EncryptionMode string // P25 CSSI: encrypted | clear
	Type           string // TETRA CallRadio: radio | PABX | PSTN
	Mode           string // TETRA: halfDuplex | fullDuplex; ChangeTalkgroup: TMO | DMO
}

// MarshalXML writes <Kind attrs...><line>..</line></Kind>.
func (n Network) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	start := xml.StartElement{Name: xml.Name{Local: string(n.Kind)}}
	for _, a := range [][2]string{{"type", n.Type}, {"priority", n.Priority}, {"encryptionMode", n.EncryptionMode}, {"mode", n.Mode}} {
		if a[1] != "" {
			start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: a[0]}, Value: a[1]})
		}
	}
	if err := e.EncodeToken(start); err != nil {
		return err
	}
	if n.Line != "" {
		if err := e.EncodeElement(n.Line, xml.StartElement{Name: xml.Name{Local: "line"}}); err != nil {
			return err
		}
	}
	if n.LineList != "" {
		if err := e.EncodeElement(n.LineList, xml.StartElement{Name: xml.Name{Local: "lineList"}}); err != nil {
			return err
		}
	}
	return e.EncodeToken(start.End())
}

// UnmarshalXML reads any network element (used by the simulator).
func (n *Network) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	n.Kind = NetworkKind(start.Name.Local)
	for _, a := range start.Attr {
		switch a.Name.Local {
		case "type":
			n.Type = a.Value
		case "priority":
			n.Priority = a.Value
		case "encryptionMode":
			n.EncryptionMode = a.Value
		case "mode":
			n.Mode = a.Value
		}
	}
	var body struct {
		Line     string `xml:"line"`
		LineList string `xml:"lineList"`
	}
	if err := d.DecodeElement(&body, &start); err != nil {
		return err
	}
	n.Line, n.LineList = strings.TrimSpace(body.Line), strings.TrimSpace(body.LineList)
	return nil
}

// networkRules: per message, which networks are allowed and what each needs.
type netRule struct {
	lineRequired bool
	priorities   []string // allowed; nil = attribute not allowed
	encryption   bool
	tetraExtras  bool // type, mode, lineList
}

var (
	p25Prio   = []string{PriorityEmergency, PriorityNormal}
	mptPrio   = []string{PriorityEmergency, PriorityPreEmptive, PriorityNormal}
	xtlPrio   = []string{PriorityNormal}
	callRules = map[NetworkKind]netRule{
		NetP25DFSI:  {lineRequired: true, priorities: p25Prio, encryption: true},
		NetP25CSSI:  {priorities: p25Prio, encryption: true},
		NetMPT1327:  {lineRequired: true, priorities: mptPrio},
		NetDMR:      {lineRequired: true, priorities: p25Prio},
		NetXTL:      {lineRequired: true, priorities: xtlPrio},
		NetMDC1200:  {lineRequired: true},
		NetTETRA:    {lineRequired: true, priorities: mptPrio, tetraExtras: true},
		NetMOTOTRBO: {lineRequired: true, priorities: p25Prio},
	}
	endRules = map[NetworkKind]netRule{
		NetP25DFSI:  {lineRequired: true},
		NetP25CSSI:  {},
		NetMPT1327:  {lineRequired: true, priorities: mptPrio},
		NetDMR:      {lineRequired: true, priorities: p25Prio},
		NetXTL:      {lineRequired: true, priorities: xtlPrio},
		NetMDC1200:  {lineRequired: true},
		NetTETRA:    {lineRequired: true, priorities: mptPrio},
		NetMOTOTRBO: {lineRequired: true, priorities: p25Prio},
	}
	dataRules = map[NetworkKind]netRule{
		NetP25DFSI:  {lineRequired: true},
		NetP25CSSI:  {},
		NetMPT1327:  {lineRequired: true},
		NetDMR:      {lineRequired: true},
		NetTETRA:    {lineRequired: true, priorities: mptPrio},
		NetMOTOTRBO: {lineRequired: true},
	}
	monitorRules = map[NetworkKind]netRule{
		NetP25DFSI: {lineRequired: true},
		NetP25CSSI: {},
	}
)

func (n Network) validate(msg string, rules map[NetworkKind]netRule) error {
	r, ok := rules[n.Kind]
	if !ok {
		return invalid(msg, "network", fmt.Sprintf("%q is not supported", n.Kind))
	}
	hasLine := n.Line != "" || (r.tetraExtras && n.LineList != "")
	if r.lineRequired && !hasLine {
		return invalid(msg, "line", "is required for "+string(n.Kind))
	}
	if !r.lineRequired && n.Line != "" {
		return invalid(msg, "line", "is not used for "+string(n.Kind))
	}
	if n.Line != "" && n.LineList != "" {
		return invalid(msg, "lineList", "cannot be combined with line")
	}
	if n.LineList != "" && !r.tetraExtras {
		return invalid(msg, "lineList", "is only valid for TETRA CallRadio")
	}
	if n.Priority != "" && !slices.Contains(r.priorities, n.Priority) {
		return invalid(msg, "priority", fmt.Sprintf("%q is not valid for %s", n.Priority, n.Kind))
	}
	if n.EncryptionMode != "" && !r.encryption {
		return invalid(msg, "encryptionMode", "is not valid for "+string(n.Kind))
	}
	if !r.tetraExtras && (n.Type != "" || n.Mode != "") {
		return invalid(msg, "type/mode", "are only valid for TETRA CallRadio")
	}
	if n.Type != "" && !slices.Contains([]string{"radio", "PABX", "PSTN"}, n.Type) {
		return invalid(msg, "type", fmt.Sprintf("%q is not radio, PABX or PSTN", n.Type))
	}
	if n.Mode != "" && !slices.Contains([]string{"halfDuplex", "fullDuplex"}, n.Mode) {
		return invalid(msg, "mode", fmt.Sprintf("%q is not halfDuplex or fullDuplex", n.Mode))
	}
	return nil
}

func required(msg, field, v string) error {
	if strings.TrimSpace(v) == "" {
		return invalid(msg, field, "is required")
	}
	return nil
}

func maxLen(msg, field, v string, n int) error {
	if len(v) > n {
		return invalid(msg, field, fmt.Sprintf("is longer than %d characters", n))
	}
	return nil
}

func oneToSix(msg, field string, v int) error {
	if v < 1 || v > 6 {
		return invalid(msg, field, "must be 1-6")
	}
	return nil
}

func radioUnit(msg, id string) error {
	if err := required(msg, "radioUnitId", id); err != nil {
		return err
	}
	return maxLen(msg, "radioUnitId", id, 20)
}

// ─── Dialling ────────────────────────────────────────────────────────────────

// DialPhone dials a phone number on an ACOM line or line group.
type DialPhone struct {
	XMLName xml.Name `xml:"DialPhone"`
	Meta
	DialType   string `xml:"dialType,attr,omitempty"` // DTMF | ISDN | PULSE
	Line       string `xml:"line"`
	DialString string `xml:"dialString"`
}

func (m *DialPhone) Validate() error {
	if err := required("DialPhone", "line", m.Line); err != nil {
		return err
	}
	if err := required("DialPhone", "dialString", m.DialString); err != nil {
		return err
	}
	if err := maxLen("DialPhone", "dialString", m.DialString, 20); err != nil {
		return err
	}
	if m.DialType != "" && !slices.Contains([]string{"DTMF", "ISDN", "PULSE"}, m.DialType) {
		return invalid("DialPhone", "dialType", "must be DTMF, ISDN or PULSE")
	}
	return nil
}

// DialSelcal dials a selcal string on an ACOM line or a global patch.
type DialSelcal struct {
	XMLName xml.Name `xml:"DialSelcal"`
	Meta
	Line        string `xml:"line,omitempty"`
	GlobalPatch string `xml:"globalPatch,omitempty"`
	DialString  string `xml:"dialString"`
}

func (m *DialSelcal) Validate() error {
	if (m.Line == "") == (m.GlobalPatch == "") {
		return invalid("DialSelcal", "line/globalPatch", "exactly one is required")
	}
	if err := required("DialSelcal", "dialString", m.DialString); err != nil {
		return err
	}
	return maxLen("DialSelcal", "dialString", m.DialString, 20)
}

// ─── Radio calls and data ────────────────────────────────────────────────────

// CallRadio calls a radio unit.
type CallRadio struct {
	XMLName xml.Name `xml:"CallRadio"`
	Meta
	RadioUnitID string  `xml:"radioUnitId,attr"`
	Network     Network `xml:"network"` // element name comes from Network.Kind
}

func (m *CallRadio) Validate() error {
	if err := radioUnit("CallRadio", m.RadioUnitID); err != nil {
		return err
	}
	return m.Network.validate("CallRadio", callRules)
}

// EndRadioCall ends a call to a radio unit. Ending an emergency call requires
// Priority "emergency".
type EndRadioCall struct {
	XMLName xml.Name `xml:"EndRadioCall"`
	Meta
	RadioUnitID string  `xml:"radioUnitId,attr"`
	Network     Network `xml:"network"`
}

func (m *EndRadioCall) Validate() error {
	if err := radioUnit("EndRadioCall", m.RadioUnitID); err != nil {
		return err
	}
	return m.Network.validate("EndRadioCall", endRules)
}

// MonitorRadio monitors a P25 radio for a period. MonitorTime is 1-3 for
// P25 DFSI and 0-2 for P25 CSSI (short, medium, long).
type MonitorRadio struct {
	XMLName xml.Name `xml:"MonitorRadio"`
	Meta
	RadioUnitID string  `xml:"radioUnitId,attr"`
	MonitorTime int     `xml:"monitorTime,attr"`
	Network     Network `xml:"network"`
}

func (m *MonitorRadio) Validate() error {
	if err := radioUnit("MonitorRadio", m.RadioUnitID); err != nil {
		return err
	}
	if err := m.Network.validate("MonitorRadio", monitorRules); err != nil {
		return err
	}
	lo := 1
	if m.Network.Kind == NetP25CSSI {
		lo = 0
	}
	if m.MonitorTime < lo || m.MonitorTime > lo+2 {
		return invalid("MonitorRadio", "monitorTime", fmt.Sprintf("must be %d-%d for %s", lo, lo+2, m.Network.Kind))
	}
	return nil
}

// Data types for SendDataMessage.
const (
	DataP25SDS      = "p25sds"
	DataTextMessage = "TextMessage"
	DataStatus      = "Status"
)

// DataPayload is the <data type="..">value</data> element.
type DataPayload struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

// SendDataMessage sends a text, status or SDS code to a radio unit.
type SendDataMessage struct {
	XMLName xml.Name `xml:"SendDataMessage"`
	Meta
	RadioUnitID string      `xml:"radioUnitId,attr"`
	Network     Network     `xml:"network"`
	Data        DataPayload `xml:"data"`
}

func (m *SendDataMessage) Validate() error {
	if err := radioUnit("SendDataMessage", m.RadioUnitID); err != nil {
		return err
	}
	if err := m.Network.validate("SendDataMessage", dataRules); err != nil {
		return err
	}
	if err := required("SendDataMessage", "data", m.Data.Value); err != nil {
		return err
	}
	want := []string{DataTextMessage, DataStatus}
	if m.Network.Kind == NetP25DFSI || m.Network.Kind == NetP25CSSI {
		want = []string{DataP25SDS}
	}
	if !slices.Contains(want, m.Data.Type) {
		return invalid("SendDataMessage", "data type", fmt.Sprintf("must be %s for %s", strings.Join(want, " or "), m.Network.Kind))
	}
	return nil
}

// ─── Lines, talkgroups, channels, paging ─────────────────────────────────────

// SelectLine selects an ACOM line at the console.
type SelectLine struct {
	XMLName xml.Name `xml:"SelectLine"`
	Meta
	Line string `xml:"line"`
}

func (m *SelectLine) Validate() error { return required("SelectLine", "line", m.Line) }

// DeselectLine deselects an ACOM line or line group.
type DeselectLine struct {
	XMLName xml.Name `xml:"DeselectLine"`
	Meta
	Line string `xml:"line"`
}

func (m *DeselectLine) Validate() error { return required("DeselectLine", "line", m.Line) }

// SelectTalkgroup selects a talkgroup (P25: SGID).
type SelectTalkgroup struct {
	XMLName xml.Name `xml:"SelectTalkgroup"`
	Meta
	TalkgroupID string `xml:"talkgroupId"`
}

func (m *SelectTalkgroup) Validate() error {
	return required("SelectTalkgroup", "talkgroupId", m.TalkgroupID)
}

// DeselectTalkgroup deselects a talkgroup.
type DeselectTalkgroup struct {
	XMLName xml.Name `xml:"DeselectTalkgroup"`
	Meta
	TalkgroupID string `xml:"talkgroupId"`
}

func (m *DeselectTalkgroup) Validate() error {
	return required("DeselectTalkgroup", "talkgroupId", m.TalkgroupID)
}

// ChangeTalkgroup changes the talkgroup of a TETRA mobile radio on a line.
// Mode is TMO or DMO (optional).
type ChangeTalkgroup struct {
	XMLName xml.Name `xml:"ChangeTalkgroup"`
	Meta
	TalkgroupID string        `xml:"talkgroupId,attr"`
	TETRA       ChangeTGTetra `xml:"TETRA"`
}

// ChangeTGTetra is the <TETRA mode=".."><line>..</line></TETRA> element.
type ChangeTGTetra struct {
	Mode string `xml:"mode,attr,omitempty"`
	Line string `xml:"line"`
}

func (m *ChangeTalkgroup) Validate() error {
	if err := required("ChangeTalkgroup", "talkgroupId", m.TalkgroupID); err != nil {
		return err
	}
	if err := required("ChangeTalkgroup", "line", m.TETRA.Line); err != nil {
		return err
	}
	if m.TETRA.Mode != "" && m.TETRA.Mode != "TMO" && m.TETRA.Mode != "DMO" {
		return invalid("ChangeTalkgroup", "mode", "must be TMO or DMO")
	}
	return nil
}

// SetRadioChannel sets the channel of an ACOM line.
type SetRadioChannel struct {
	XMLName xml.Name `xml:"SetRadioChannel"`
	Meta
	Line      string `xml:"line"`
	ChannelID int    `xml:"channelId"`
}

func (m *SetRadioChannel) Validate() error {
	if err := required("SetRadioChannel", "line", m.Line); err != nil {
		return err
	}
	if m.ChannelID < 0 {
		return invalid("SetRadioChannel", "channelId", "must not be negative")
	}
	return nil
}

// InstantPage sends an instant page now, or stacks it (StackEntry "Enable").
type InstantPage struct {
	XMLName xml.Name `xml:"InstantPage"`
	Meta
	StackEntry string `xml:"stackEntry,attr,omitempty"` // Enable | Disable
	PageName   string `xml:"pageName"`
}

func (m *InstantPage) Validate() error {
	if err := required("InstantPage", "pageName", m.PageName); err != nil {
		return err
	}
	if m.StackEntry != "" && m.StackEntry != "Enable" && m.StackEntry != "Disable" {
		return invalid("InstantPage", "stackEntry", "must be Enable or Disable")
	}
	return nil
}

// ─── Patches ─────────────────────────────────────────────────────────────────

// AddLineToPatchElement is the root element name for AddLineToPatch. The ICD's
// request format says "AddToPatch" but its example says "AddLineToPatch"
// (UNCONFIRMED); the example matches the naming of the other patch messages.
// Set it to "AddToPatch" if the console rejects the default.
var AddLineToPatchElement = "AddLineToPatch"

// AddLineToPatch adds an ACOM line to patch 1-6.
type AddLineToPatch struct {
	Meta
	Line    string
	PatchID int
}

func (m *AddLineToPatch) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	type body struct {
		Meta
		Line    string `xml:"line"`
		PatchID int    `xml:"patchId"`
	}
	return e.EncodeElement(body{m.Meta, m.Line, m.PatchID}, xml.StartElement{Name: xml.Name{Local: AddLineToPatchElement}})
}

func (m *AddLineToPatch) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var b struct {
		Meta
		Line    string `xml:"line"`
		PatchID int    `xml:"patchId"`
	}
	if err := d.DecodeElement(&b, &start); err != nil {
		return err
	}
	m.Meta, m.Line, m.PatchID = b.Meta, b.Line, b.PatchID
	return nil
}

func (m *AddLineToPatch) Validate() error {
	if err := required("AddLineToPatch", "line", m.Line); err != nil {
		return err
	}
	return oneToSix("AddLineToPatch", "patchId", m.PatchID)
}

// RemoveLineFromPatch removes an ACOM line from its patch.
type RemoveLineFromPatch struct {
	XMLName xml.Name `xml:"RemoveLineFromPatch"`
	Meta
	Line string `xml:"line"`
}

func (m *RemoveLineFromPatch) Validate() error {
	return required("RemoveLineFromPatch", "line", m.Line)
}

// AddTalkgroupToPatch adds a talkgroup to patch 1-6.
type AddTalkgroupToPatch struct {
	XMLName xml.Name `xml:"AddTalkgroupToPatch"`
	Meta
	TalkgroupID string `xml:"talkgroupId"`
	PatchID     int    `xml:"patchId"`
}

func (m *AddTalkgroupToPatch) Validate() error {
	if err := required("AddTalkgroupToPatch", "talkgroupId", m.TalkgroupID); err != nil {
		return err
	}
	return oneToSix("AddTalkgroupToPatch", "patchId", m.PatchID)
}

// RemoveTalkgroupFromPatch removes a talkgroup from its patch.
type RemoveTalkgroupFromPatch struct {
	XMLName xml.Name `xml:"RemoveTalkgroupFromPatch"`
	Meta
	TalkgroupID string `xml:"talkgroupId"`
}

func (m *RemoveTalkgroupFromPatch) Validate() error {
	return required("RemoveTalkgroupFromPatch", "talkgroupId", m.TalkgroupID)
}

// ─── Conferences (the console must join the conference first) ────────────────

// AddLineToConference adds an ACOM line to conference 1-6.
type AddLineToConference struct {
	XMLName xml.Name `xml:"AddLineToConference"`
	Meta
	Line         string `xml:"line"`
	ConferenceID int    `xml:"conferenceId"`
}

func (m *AddLineToConference) Validate() error {
	if err := required("AddLineToConference", "line", m.Line); err != nil {
		return err
	}
	return oneToSix("AddLineToConference", "conferenceId", m.ConferenceID)
}

// RemoveLineFromConference removes an ACOM line from conference 1-6.
type RemoveLineFromConference struct {
	XMLName xml.Name `xml:"RemoveLineFromConference"`
	Meta
	Line         string `xml:"line"`
	ConferenceID int    `xml:"conferenceId"`
}

func (m *RemoveLineFromConference) Validate() error {
	if err := required("RemoveLineFromConference", "line", m.Line); err != nil {
		return err
	}
	return oneToSix("RemoveLineFromConference", "conferenceId", m.ConferenceID)
}

// AddTalkgroupToConference adds a talkgroup to conference 1-6.
type AddTalkgroupToConference struct {
	XMLName xml.Name `xml:"AddTalkgroupToConference"`
	Meta
	TalkgroupID  string `xml:"talkgroupId"`
	ConferenceID int    `xml:"conferenceId"`
}

func (m *AddTalkgroupToConference) Validate() error {
	if err := required("AddTalkgroupToConference", "talkgroupId", m.TalkgroupID); err != nil {
		return err
	}
	return oneToSix("AddTalkgroupToConference", "conferenceId", m.ConferenceID)
}

// RemoveTalkgroupFromConference removes a talkgroup from conference 1-6.
type RemoveTalkgroupFromConference struct {
	XMLName xml.Name `xml:"RemoveTalkgroupFromConference"`
	Meta
	TalkgroupID  string `xml:"talkgroupId"`
	ConferenceID int    `xml:"conferenceId"`
}

func (m *RemoveTalkgroupFromConference) Validate() error {
	if err := required("RemoveTalkgroupFromConference", "talkgroupId", m.TalkgroupID); err != nil {
		return err
	}
	return oneToSix("RemoveTalkgroupFromConference", "conferenceId", m.ConferenceID)
}

// JoinConference adds the operator to conference 1-6.
type JoinConference struct {
	XMLName xml.Name `xml:"JoinConference"`
	Meta
	ConferenceID int `xml:"conferenceId"`
}

func (m *JoinConference) Validate() error {
	return oneToSix("JoinConference", "conferenceId", m.ConferenceID)
}

// LeaveConference removes the operator from the current conference.
type LeaveConference struct {
	XMLName xml.Name `xml:"LeaveConference"`
	Meta
}

func (m *LeaveConference) Validate() error { return nil }

// ─── Console session ─────────────────────────────────────────────────────────

// ConsoleLogOn logs the operator on. The ICD sends the password in plain
// text; never log this message.
type ConsoleLogOn struct {
	XMLName xml.Name `xml:"ConsoleLogOn"`
	Meta
	LogOnName string `xml:"logOnName"`
	Profile   string `xml:"profile,omitempty"`
	Screen    string `xml:"screen,omitempty"`
	Password  string `xml:"password"`
}

func (m *ConsoleLogOn) Validate() error {
	if err := required("ConsoleLogOn", "logOnName", m.LogOnName); err != nil {
		return err
	}
	return maxLen("ConsoleLogOn", "password", m.Password, 20)
}

// ConsoleLogOff logs the operator off.
type ConsoleLogOff struct {
	XMLName xml.Name `xml:"ConsoleLogOff"`
	Meta
}

func (m *ConsoleLogOff) Validate() error { return nil }

// ConsoleStatus asks the console for its status; the reply is a StatusResponse.
type ConsoleStatus struct {
	XMLName xml.Name `xml:"ConsoleStatus"`
	Meta
}

func (m *ConsoleStatus) Validate() error { return nil }

// Ptt activates or deactivates PTT on the selected line(s). If PTT is
// overridden, the console sends an unsolicited FaultResponse.
type Ptt struct {
	XMLName xml.Name `xml:"Ptt"`
	Meta
	State string `xml:"state,attr"` // On | Off
}

func (m *Ptt) Validate() error {
	if m.State != "On" && m.State != "Off" {
		return invalid("Ptt", "state", "must be On or Off")
	}
	return nil
}

// ─── StatusResponse ──────────────────────────────────────────────────────────

// StatusResponse is the console's reply to ConsoleStatus.
type StatusResponse struct {
	XMLName xml.Name `xml:"StatusResponse"`
	Meta
	ConsoleStatus struct {
		Status    string      `xml:"status,attr"` // online | offline
		Selected  []TypedList `xml:"selected"`
		Monitored []TypedList `xml:"monitored"`
	} `xml:"consoleStatus"`
}

// TypedList is a comma-separated id list for a resource type
// (radio, phone, globalPatch), e.g. "1,2,4-6,100".
type TypedList struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

// Online reports whether the console is ready for other requests.
func (s *StatusResponse) Online() bool {
	return strings.EqualFold(s.ConsoleStatus.Status, "online")
}

// Selected returns the selected ids of a type ("radio", "phone", "globalPatch").
func (s *StatusResponse) Selected(typ string) ([]int, error) {
	return listOf(s.ConsoleStatus.Selected, typ)
}

// Monitored returns the monitored ids of a type.
func (s *StatusResponse) Monitored(typ string) ([]int, error) {
	return listOf(s.ConsoleStatus.Monitored, typ)
}

func listOf(lists []TypedList, typ string) ([]int, error) {
	var out []int
	for _, l := range lists {
		if strings.EqualFold(l.Type, typ) {
			ids, err := ParseIDList(l.Value)
			if err != nil {
				return nil, err
			}
			out = append(out, ids...)
		}
	}
	return out, nil
}
