package messages

import (
	"encoding/xml"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// canon turns XML into a whitespace-insensitive token list for comparison.
func canon(t *testing.T, s string) []string {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(Sanitize(s)))
	var out []string
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				return out
			}
			t.Fatalf("canon %q: %v", s, err)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			e := "<" + v.Name.Local
			for _, a := range v.Attr {
				e += " " + a.Name.Local + "=" + a.Value
			}
			out = append(out, e+">")
		case xml.EndElement:
			out = append(out, "</"+v.Name.Local+">")
		case xml.CharData:
			if s := strings.TrimSpace(string(v)); s != "" {
				out = append(out, s)
			}
		}
	}
}

// icdExamples: each request value and the matching example XML from ICD
// 025-9595 (curly quotes and spacing kept as printed).
var icdExamples = []struct {
	name string
	req  Request
	xml  string
}{
	{"DialPhone", &DialPhone{Line: "10", DialString: "0738564888"},
		`<DialPhone><line>10</line><dialString>0738564888</dialString></DialPhone>`},
	{"DialPhone ISDN", &DialPhone{DialType: "ISDN", Line: "100", DialString: "0738564888"},
		`<DialPhone dialType=”ISDN”><line>100</line><dialString>0738564888</dialString></DialPhone>`},
	{"DialSelcal line", &DialSelcal{Line: "50", DialString: "12345C"},
		`<DialSelcal><line>50</line><dialString>12345C</dialString></DialSelcal>`},
	{"DialSelcal patch", &DialSelcal{GlobalPatch: "2", DialString: "12345C"},
		`<DialSelcal><globalPatch>2</globalPatch><dialString>12345C</dialString></DialSelcal>`},
	{"CallRadio P25DFSI", &CallRadio{RadioUnitID: "674007.2773.123", Network: Network{Kind: NetP25DFSI, Priority: "emergency", EncryptionMode: "clear", Line: "10"}},
		`<CallRadio radioUnitId="674007.2773.123"><P25dfsi priority="emergency" encryptionMode="clear"><line>10</line></P25dfsi></CallRadio>`},
	{"CallRadio P25CSSI", &CallRadio{RadioUnitID: "674007.2773.123", Network: Network{Kind: NetP25CSSI, Priority: "normal", EncryptionMode: "clear"}},
		`<CallRadio radioUnitId="674007.2773.123"><P25cssi priority="normal" encryptionMode="clear"/></CallRadio>`},
	{"CallRadio DMR", &CallRadio{RadioUnitID: "202", Network: Network{Kind: NetDMR, Priority: "normal", Line: "647"}},
		`<CallRadio radioUnitId="202"><DMR priority="normal"><line>647</line></DMR></CallRadio>`},
	{"CallRadio XTL", &CallRadio{RadioUnitID: "3002", Network: Network{Kind: NetXTL, Priority: "normal", Line: "904"}},
		`<CallRadio radioUnitId="3002"><XTL priority="normal"><line>904</line></XTL></CallRadio>`},
	{"CallRadio MDC1200", &CallRadio{RadioUnitID: "0002", Network: Network{Kind: NetMDC1200, Line: "1201"}},
		`<CallRadio radioUnitId="0002"><Mdc1200><line>1201</line></Mdc1200></CallRadio>`},
	{"CallRadio TETRA", &CallRadio{RadioUnitID: "310000800000022", Network: Network{Kind: NetTETRA, Type: "radio", Priority: "normal", Mode: "halfDuplex", Line: "657"}},
		`<CallRadio radioUnitId="310000800000022"><TETRA type="radio" priority="normal" mode="halfDuplex"><line>657</line></TETRA></CallRadio>`},
	{"CallRadio TETRA lineList", &CallRadio{RadioUnitID: "310000800000022", Network: Network{Kind: NetTETRA, Type: "radio", Priority: "normal", Mode: "halfDuplex", LineList: "Radios"}},
		`<CallRadio radioUnitId="310000800000022"><TETRA type="radio" priority="normal" mode="halfDuplex"><lineList>Radios</lineList></TETRA></CallRadio>`},
	{"CallRadio MOTOTRBO", &CallRadio{RadioUnitID: "4021", Network: Network{Kind: NetMOTOTRBO, Priority: "normal", Line: "204"}},
		`<CallRadio radioUnitId="4021"><MOTOTRBO priority="normal"><line>204</line></MOTOTRBO ></CallRadio>`},
	{"EndRadioCall P25DFSI", &EndRadioCall{RadioUnitID: "674007.2773.123", Network: Network{Kind: NetP25DFSI, Line: "10"}},
		`<EndRadioCall radioUnitId="674007.2773.123"><P25dfsi><line>10</line></P25dfsi></EndRadioCall>`},
	{"EndRadioCall P25CSSI", &EndRadioCall{RadioUnitID: "674007.2773.123", Network: Network{Kind: NetP25CSSI}},
		`<EndRadioCall radioUnitId="674007.2773.123"><P25cssi/></EndRadioCall>`},
	{"EndRadioCall TETRA", &EndRadioCall{RadioUnitID: "310000800000022", Network: Network{Kind: NetTETRA, Priority: "normal", Line: "657"}},
		`<EndRadioCall radioUnitId="310000800000022"><TETRA priority="normal"><line>657</line></TETRA></EndRadioCall>`},
	{"MonitorRadio DFSI", &MonitorRadio{RadioUnitID: "674007.2773.123", MonitorTime: 1, Network: Network{Kind: NetP25DFSI, Line: "10"}},
		`<MonitorRadio radioUnitId ="674007.2773.123" monitorTime="1"><P25dfsi><line>10</line></P25dfsi></MonitorRadio>`},
	{"MonitorRadio CSSI", &MonitorRadio{RadioUnitID: "674007.2773.123", MonitorTime: 2, Network: Network{Kind: NetP25CSSI}},
		`<MonitorRadio radioUnitId ="674007.2773.123" monitorTime="2"><P25cssi/></MonitorRadio>`},
	{"SendData P25DFSI", &SendDataMessage{RadioUnitID: "674007.2773.123", Network: Network{Kind: NetP25DFSI, Line: "10"}, Data: DataPayload{Type: "p25sds", Value: "99"}},
		`<SendDataMessage radioUnitId = "674007.2773.123" ><P25dfsi><line>10</line></P25dfsi><data type="p25sds" >99</data></SendDataMessage>`},
	{"SendData Mpt1327", &SendDataMessage{RadioUnitID: "229", Network: Network{Kind: NetMPT1327, Line: "701"}, Data: DataPayload{Type: "Status", Value: "5"}},
		`<SendDataMessage radioUnitId="229" ><Mpt1327><line>701</line></Mpt1327><data type="Status">5</data></SendDataMessage>`},
	{"SendData DMR", &SendDataMessage{RadioUnitID: "202", Network: Network{Kind: NetDMR, Line: "674"}, Data: DataPayload{Type: "TextMessage", Value: "At Lunch"}},
		`<SendDataMessage radioUnitId="202" ><DMR><line>674</line></DMR><data type="TextMessage">At Lunch</data></SendDataMessage>`},
	{"SendData TETRA", &SendDataMessage{RadioUnitID: "310000800000022", Network: Network{Kind: NetTETRA, Priority: "normal", Line: "657"}, Data: DataPayload{Type: "Status", Value: "33001"}},
		`<SendDataMessage radioUnitId="310000800000022" ><TETRA priority="normal" ><line>657</line></TETRA><data type="Status">33001</data></SendDataMessage>`},
	{"SelectLine", &SelectLine{Line: "10"}, `<SelectLine><line>10</line></SelectLine>`},
	{"DeselectLine", &DeselectLine{Line: "10"}, `<DeselectLine><line>10</line></DeselectLine>`},
	{"SelectTalkgroup", &SelectTalkgroup{TalkgroupID: "674007.2773.100"}, `<SelectTalkgroup><talkgroupId>674007.2773.100</talkgroupId></SelectTalkgroup>`},
	{"DeselectTalkgroup", &DeselectTalkgroup{TalkgroupID: "674007.2773.100"}, `<DeselectTalkgroup><talkgroupId>674007.2773.100</talkgroupId></DeselectTalkgroup>`},
	{"ChangeTalkgroup", &ChangeTalkgroup{TalkgroupID: "1001", TETRA: ChangeTGTetra{Mode: "TMO", Line: "657"}},
		`<ChangeTalkgroup talkgroupId="1001" ><TETRA mode="TMO"><line>657</line></TETRA></ChangeTalkgroup>`},
	{"SetRadioChannel", &SetRadioChannel{Line: "10", ChannelID: 22}, `<SetRadioChannel><line>10</line><channelId>22</channelId></SetRadioChannel>`},
	{"InstantPage", &InstantPage{PageName: "DTMF8080"}, `<InstantPage><pageName>DTMF8080</pageName></InstantPage>`},
	{"InstantPage stack", &InstantPage{StackEntry: "Enable", PageName: "DTMF8080"}, `<InstantPage stackEntry="Enable"><pageName>DTMF8080</pageName></InstantPage>`},
	{"AddLineToPatch", &AddLineToPatch{Line: "10", PatchID: 3}, `<AddLineToPatch><line>10</line><patchId>3</patchId></AddLineToPatch>`},
	{"RemoveLineFromPatch", &RemoveLineFromPatch{Line: "10"}, `<RemoveLineFromPatch><line>10</line></RemoveLineFromPatch>`},
	{"AddTalkgroupToPatch", &AddTalkgroupToPatch{TalkgroupID: "674007.2773.100", PatchID: 3},
		`<AddTalkgroupToPatch><talkgroupId>674007.2773.100</talkgroupId><patchId>3</patchId></AddTalkgroupToPatch>`},
	{"RemoveTalkgroupFromPatch", &RemoveTalkgroupFromPatch{TalkgroupID: "674007.2773.100"},
		`<RemoveTalkgroupFromPatch><talkgroupId>674007.2773.100</talkgroupId></RemoveTalkgroupFromPatch>`},
	{"AddLineToConference", &AddLineToConference{Line: "10", ConferenceID: 3},
		`<AddLineToConference><line>10</line><conferenceId>3</conferenceId></AddLineToConference>`},
	{"RemoveLineFromConference", &RemoveLineFromConference{Line: "10", ConferenceID: 3},
		`<RemoveLineFromConference><line>10</line><conferenceId>3</conferenceId></RemoveLineFromConference>`},
	{"AddTalkgroupToConference", &AddTalkgroupToConference{TalkgroupID: "674007.2773.100", ConferenceID: 3},
		`<AddTalkgroupToConference><talkgroupId>674007.2773.100</talkgroupId><conferenceId>3</conferenceId></AddTalkgroupToConference>`},
	{"RemoveTalkgroupFromConference", &RemoveTalkgroupFromConference{TalkgroupID: "674007.2773.100", ConferenceID: 3},
		`<RemoveTalkgroupFromConference><talkgroupId>674007.2773.100</talkgroupId><conferenceId>3</conferenceId></RemoveTalkgroupFromConference>`},
	{"JoinConference", &JoinConference{ConferenceID: 3}, `<JoinConference><conferenceId>3</conferenceId></JoinConference>`},
	{"LeaveConference", &LeaveConference{}, `<LeaveConference/>`},
	{"ConsoleLogOn", &ConsoleLogOn{LogOnName: "johnsmith", Profile: "Dispatcher", Screen: "supervisor", Password: "zetron"},
		`<ConsoleLogOn><logOnName>johnsmith</logOnName><profile>Dispatcher</profile><screen>supervisor</screen><password>zetron</password></ConsoleLogOn>`},
	{"ConsoleLogOff", &ConsoleLogOff{}, `<ConsoleLogOff/>`},
	{"ConsoleStatus", &ConsoleStatus{}, `<ConsoleStatus/>`},
	{"Ptt", &Ptt{State: "On"}, `<Ptt state="On"/>`},
	{"MessageRequest", &MessageRequest{Messages: []Subscription{
		{Name: "Cli", Category: "Radio", Resources: "10-50"}, {Name: "Cli", Category: "TalkGroup", Resources: "1-5"},
		{Name: "LineAction", Category: "Phone", Resources: "1-100"}, {Name: "GlobalPatchAction", Category: "All", Resources: "1-5"},
		{Name: "PTT", Category: "P25CSSI"}, {Name: "CallData", Category: "P25CSSI"}}},
		`<MessageRequest><Message name="Cli" category="Radio" resources="10-50"/><Message name="Cli" category="TalkGroup" resources="1-5"/><Message name="LineAction" category="Phone" resources="1-100"/><Message name="GlobalPatchAction" category="All" resources="1-5"/><Message name="PTT" category="P25CSSI"/><Message name="CallData" category="P25CSSI"/></MessageRequest>`},
}

func TestMarshalMatchesICDExamples(t *testing.T) {
	for _, ex := range icdExamples {
		got, err := Marshal(ex.req)
		if err != nil {
			t.Errorf("%s: %v", ex.name, err)
			continue
		}
		if g, w := canon(t, got), canon(t, ex.xml); !reflect.DeepEqual(g, w) {
			t.Errorf("%s:\n got %v\nwant %v", ex.name, g, w)
		}
	}
}

func TestDecodeICDExamplesRoundTrip(t *testing.T) {
	for _, ex := range icdExamples {
		_, req, err := DecodeRequest(ex.xml)
		if err != nil {
			t.Errorf("%s: %v", ex.name, err)
			continue
		}
		if err := req.Validate(); err != nil {
			t.Errorf("%s: decoded request invalid: %v", ex.name, err)
		}
		// Decoding fills XMLName, so compare what each one encodes to.
		got, _ := Marshal(req)
		want, _ := Marshal(ex.req)
		if !reflect.DeepEqual(canon(t, got), canon(t, want)) {
			t.Errorf("%s: decoded %#v, want %#v", ex.name, req, ex.req)
		}
	}
	// The ICD's request format names the patch message AddToPatch.
	name, req, err := DecodeRequest(`<AddToPatch><line>10</line><patchId>3</patchId></AddToPatch>`)
	if err != nil || name != "AddToPatch" || req.(*AddLineToPatch).PatchID != 3 {
		t.Errorf("AddToPatch: %v %#v %v", name, req, err)
	}
}

func TestMetaEchoed(t *testing.T) {
	r := &SelectLine{Line: "10"}
	SetMeta(r, "abc-1", "automax")
	got, _ := Marshal(r)
	if !strings.Contains(got, `id="abc-1"`) || !strings.Contains(got, `requester="automax"`) || RequestID(r) != "abc-1" {
		t.Errorf("meta not written: %s", got)
	}
	_, id, _ := Root(got)
	if id != "abc-1" {
		t.Errorf("Root id = %q", id)
	}
}

func TestValidationRejects(t *testing.T) {
	bad := map[string]Request{
		"no radio":             &CallRadio{Network: Network{Kind: NetDMR, Line: "1"}},
		"long radio id":        &CallRadio{RadioUnitID: strings.Repeat("1", 21), Network: Network{Kind: NetDMR, Line: "1"}},
		"unknown network":      &CallRadio{RadioUnitID: "1", Network: Network{Kind: "Analog", Line: "1"}},
		"dmr without line":     &CallRadio{RadioUnitID: "1", Network: Network{Kind: NetDMR}},
		"cssi with line":       &CallRadio{RadioUnitID: "1", Network: Network{Kind: NetP25CSSI, Line: "1"}},
		"xtl emergency":        &CallRadio{RadioUnitID: "1", Network: Network{Kind: NetXTL, Line: "1", Priority: "emergency"}},
		"dmr preEmptive":       &CallRadio{RadioUnitID: "1", Network: Network{Kind: NetDMR, Line: "1", Priority: "preEmptive"}},
		"dmr encryption":       &CallRadio{RadioUnitID: "1", Network: Network{Kind: NetDMR, Line: "1", EncryptionMode: "clear"}},
		"lineList not tetra":   &CallRadio{RadioUnitID: "1", Network: Network{Kind: NetDMR, LineList: "1-5"}},
		"tetra bad mode":       &CallRadio{RadioUnitID: "1", Network: Network{Kind: NetTETRA, Line: "1", Mode: "simplex"}},
		"end tetra mode":       &EndRadioCall{RadioUnitID: "1", Network: Network{Kind: NetTETRA, Line: "1", Mode: "halfDuplex"}},
		"monitor dmr":          &MonitorRadio{RadioUnitID: "1", MonitorTime: 1, Network: Network{Kind: NetDMR, Line: "1"}},
		"monitor dfsi time 0":  &MonitorRadio{RadioUnitID: "1", MonitorTime: 0, Network: Network{Kind: NetP25DFSI, Line: "1"}},
		"monitor cssi time 3":  &MonitorRadio{RadioUnitID: "1", MonitorTime: 3, Network: Network{Kind: NetP25CSSI}},
		"data xtl":             &SendDataMessage{RadioUnitID: "1", Network: Network{Kind: NetXTL, Line: "1"}, Data: DataPayload{Type: "Status", Value: "1"}},
		"data p25 text":        &SendDataMessage{RadioUnitID: "1", Network: Network{Kind: NetP25CSSI}, Data: DataPayload{Type: "TextMessage", Value: "x"}},
		"data empty":           &SendDataMessage{RadioUnitID: "1", Network: Network{Kind: NetDMR, Line: "1"}, Data: DataPayload{Type: "Status"}},
		"dial too long":        &DialPhone{Line: "1", DialString: strings.Repeat("9", 21)},
		"dial type":            &DialPhone{Line: "1", DialString: "1", DialType: "SIP"},
		"selcal both":          &DialSelcal{Line: "1", GlobalPatch: "2", DialString: "1"},
		"selcal none":          &DialSelcal{DialString: "1"},
		"patch 7":              &AddLineToPatch{Line: "1", PatchID: 7},
		"patch 0":              &AddTalkgroupToPatch{TalkgroupID: "1", PatchID: 0},
		"conference 7":         &JoinConference{ConferenceID: 7},
		"change tg mode":       &ChangeTalkgroup{TalkgroupID: "1", TETRA: ChangeTGTetra{Line: "1", Mode: "X"}},
		"page stack":           &InstantPage{PageName: "p", StackEntry: "Yes"},
		"logon long password":  &ConsoleLogOn{LogOnName: "a", Password: strings.Repeat("x", 21)},
		"ptt state":            &Ptt{State: "on"},
		"sub empty":            &MessageRequest{},
		"sub unknown name":     &MessageRequest{Messages: []Subscription{{Name: "Foo", Category: "All"}}},
		"sub bad category":     &MessageRequest{Messages: []Subscription{{Name: "PTT", Category: "Radio"}}},
		"sub calldata res":     &MessageRequest{Messages: []Subscription{{Name: "CallData", Category: "All", Resources: "1-2"}}},
		"sub resources letter": &MessageRequest{Messages: []Subscription{{Name: "Cli", Category: "Radio", Resources: "1-a"}}},
	}
	for name, r := range bad {
		_, err := Marshal(r)
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("%s: want ValidationError, got %v", name, err)
		}
	}
}

func TestAddLineToPatchElementOverride(t *testing.T) {
	defer func(old string) { AddLineToPatchElement = old }(AddLineToPatchElement)
	AddLineToPatchElement = "AddToPatch"
	got, _ := Marshal(&AddLineToPatch{Line: "10", PatchID: 3})
	if !strings.HasPrefix(got, "<AddToPatch>") {
		t.Errorf("got %s", got)
	}
}

func TestParseReply(t *testing.T) {
	if st, err := ParseReply(`<SuccessResponse id="CadID-0001"/>`); st != nil || err != nil {
		t.Errorf("success: %v %v", st, err)
	}
	// Example from ICD 025-9594 (nested exceptions).
	fault := `<FaultResponse id="CadID-0001">
	  <Exception type="System.InvalidOperationException">
	    <message>The requested operation is not supported.</message><detail></detail>
	    <Exception type="System.ArgumentException">
	      <message>Input data has invalid format.</message><detail></detail>
	      <Exception type="System.Exception"><message>Object reference not set to an instance of an
	               object.</message><detail></detail></Exception>
	    </Exception>
	  </Exception>
	</FaultResponse>`
	_, err := ParseReply(fault)
	var f *Fault
	if !errors.As(err, &f) || f.ID != "CadID-0001" || f.Type != "System.InvalidOperationException" ||
		f.Message != "The requested operation is not supported." || len(f.Chain) != 3 || f.Chain[2].Type != "System.Exception" {
		t.Fatalf("fault = %#v", f)
	}
	if !strings.Contains(f.Error(), "System.ArgumentException") {
		t.Errorf("Error() = %s", f.Error())
	}
	// StatusResponse exactly as printed in ICD 025-9595 (self-closed tag, curly quotes).
	status := `<StatusResponse>
	    <consoleStatus status="online"/>
	        <selected type=”radio”>1,2,4-6,100</selected>
	        <selected type=”phone”>10</selected>
	        <selected type=”globalPatch”>1-3</selected>
	        <monitored type=”radio”>3</monitored>
	        <monitored type=”globalPatch”>4</monitored>
	    </consoleStatus>
	</StatusResponse>`
	st, err := ParseReply(status)
	if err != nil || st == nil || !st.Online() {
		t.Fatalf("status: %#v %v", st, err)
	}
	if ids, _ := st.Selected("radio"); !reflect.DeepEqual(ids, []int{1, 2, 4, 5, 6, 100}) {
		t.Errorf("selected radio = %v", ids)
	}
	if ids, _ := st.Monitored("globalPatch"); !reflect.DeepEqual(ids, []int{4}) {
		t.Errorf("monitored patch = %v", ids)
	}
	if _, err := ParseReply(`<Hello/>`); !errors.Is(err, ErrUnknownMessage) {
		t.Errorf("unknown reply: %v", err)
	}
	if _, err := ParseReply(`not xml`); err == nil {
		t.Error("want error for non-XML")
	}
}

func TestParseCadMessageExamples(t *testing.T) {
	cli := `<CadMessage><Header><Acom id="3" name="Zetron"/><Resource id="2" category="Radio"/>
	  <EventTime>2010-06-25T15:27:55</EventTime></Header>
	  <Message name="Cli"><Cli number="234517" type="SELCAL" consoleList="1,2,3,4"/></Message></CadMessage>`
	m, err := ParseCadMessage(cli)
	if err != nil || m.Header.Acom.ID != 3 || m.Header.Resource.ID != "2" || m.Message.Cli.Number != "234517" {
		t.Fatalf("cli: %#v %v", m, err)
	}
	if ts, err := m.Header.Time(time.UTC); err != nil || ts.Format(time.RFC3339) != "2010-06-25T15:27:55Z" {
		t.Errorf("EventTime = %v %v", ts, err)
	}

	ptt := `<CadMessage><Header><Acom id="3" name="Zetron"/><Resource id="" category="P25CSSI"/>
	  <EventTime>2012-09-20T13:01:40</EventTime></Header><Message name="PTT">
	  <PTT type="Group" sourceId="4357.232.82" destinationId="4357.232.9" direction="Incoming" pttType="Start" talkgroups="1.1.123;1.1.456" />
	  </Message></CadMessage>`
	if m, err := ParseCadMessage(ptt); err != nil || m.Message.PTT.PttType != "Start" || len(m.Message.PTT.TalkgroupList()) != 2 {
		t.Errorf("ptt: %#v %v", m, err)
	}

	gpa := `<CadMessage><Header><Acom id="3" name="Zetron" /><Resource id="1" category="GlobalPatch"/>
	  <EventTime>2010-06-25T15:27:55</EventTime></Header><Message name="GlobalPatchAction">
	  <GlobalPatchAction action="Select" actionData="HS" console="33"/></Message></CadMessage>`
	if m, err := ParseCadMessage(gpa); err != nil || m.Message.GlobalPatchAction.ActionData != "HS" {
		t.Errorf("gpa: %v", err)
	}

	// CallData from ICD 025-9626 (the printed example ends with a stray
	// "<CadMessage>"; a real message closes it).
	call := `<CadMessage><Header><Acom id="3" name="Zetron"/><Resource id="" category="P25CSSI"/>
	  <EventTime>2014-03-19T07:17:34</EventTime></Header><Message name="CallData">
	  <CallData reference="[10]Rack-11|RFSS-4(20140319071734)9">
	    <FieldData fieldType="CreateTime">19-Mar-2014 07:17:34 +10:00</FieldData>
	    <FieldData fieldType="CLI">571854.1774.34002</FieldData>
	    <FieldData fieldType="CND">571854.1774.3001</FieldData>
	    <FieldData fieldType="Group">SGID-571854.1774.3003</FieldData>
	    <FieldData fieldType="RequestCounter">1</FieldData>
	    <FieldData fieldType="Version">0</FieldData>
	    <FieldData fieldType="Priority">4#Normal</FieldData>
	    <FieldData fieldType="Direction">0#In</FieldData>
	    <FieldData fieldType="Protocol">2#P25CSSI</FieldData>
	    <FieldData fieldType="CallType">10#RequestToTalk</FieldData>
	    <FieldData fieldType="State">2#Unanswered</FieldData>
	    <FieldData fieldType="CallLocation">Location-'24.7136'/'46.6753'</FieldData>
	  </CallData></Message></CadMessage>`
	m, err = ParseCadMessage(call)
	if err != nil {
		t.Fatal(err)
	}
	cd := m.Message.CallData
	if cd.Reference != "[10]Rack-11|RFSS-4(20140319071734)9" {
		t.Errorf("reference %q", cd.Reference)
	}
	if v, _ := cd.Field(FieldCLI); v != "571854.1774.34002" {
		t.Errorf("CLI %q", v)
	}
	if e, ok, err := cd.EnumField(FieldState); !ok || err != nil || e.Code != StateUnanswered || e.Text != "Unanswered" {
		t.Errorf("State %v %v %v", e, ok, err)
	}
	if n, ok, _ := cd.IntField(FieldVersion); !ok || n != 0 {
		t.Errorf("Version %d %v", n, ok)
	}
	if ts, ok, err := cd.TimeField(FieldCreateTime); !ok || err != nil || ts.UTC().Format(time.RFC3339) != "2014-03-18T21:17:34Z" {
		t.Errorf("CreateTime %v %v %v", ts, ok, err)
	}
	if loc, ok, err := cd.LocationField(); !ok || err != nil || loc.Latitude != 24.7136 || loc.Longitude != 46.6753 {
		t.Errorf("CallLocation %v %v %v", loc, ok, err)
	}
	if _, ok, _ := cd.EnumField(FieldMode); ok {
		t.Error("absent Mode must report ok=false")
	}

	if _, err := ParseCadMessage(`<CadMessage><Header/><Message name="Cli"/></CadMessage>`); !errors.Is(err, ErrUnknownMessage) {
		t.Errorf("name without element: %v", err)
	}
}

func TestLocationVariants(t *testing.T) {
	for in, ok := range map[string]bool{
		"Location-24.7/46.6": true, "Location-'-33.86'/'151.2'": true, "Location-x/1": false, "Location-24.7": false, "Location-95/10": false,
	} {
		cd := &CallData{Fields: []FieldData{{FieldType: FieldCallLocation, Value: in}}}
		_, got, err := cd.LocationField()
		if got != ok || (err == nil) != ok {
			t.Errorf("%q: ok=%v err=%v", in, got, err)
		}
	}
}

func TestSubscriptionMatches(t *testing.T) {
	s := Subscription{Name: "Cli", Category: "Radio", Resources: "10-50"}
	if !s.Matches("Cli", "Radio", "20") || s.Matches("Cli", "Radio", "51") || s.Matches("Cli", "Phone", "20") || s.Matches("LineAction", "Radio", "20") {
		t.Error("resource/category filter wrong")
	}
	all := Subscription{Name: "CallData", Category: "All"}
	if !all.Matches("CallData", "P25CSSI", "") {
		t.Error("All must match any category")
	}
}

func TestParseIDList(t *testing.T) {
	if ids, err := ParseIDList(" 1, 2,4-6 ,100"); err != nil || !reflect.DeepEqual(ids, []int{1, 2, 4, 5, 6, 100}) {
		t.Errorf("got %v %v", ids, err)
	}
	for _, bad := range []string{"a", "5-1", "1-", "0-20000"} {
		if _, err := ParseIDList(bad); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}
