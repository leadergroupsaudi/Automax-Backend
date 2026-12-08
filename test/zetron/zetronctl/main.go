// Command zetronctl talks to a Zetron console or Surveyor from the command
// line, for commissioning and troubleshooting on site.
//
//	zetronctl status -acs 10.0.5.21:22025
//	zetronctl send   -acs 10.0.5.21:22025 '<SelectLine><line>10</line></SelectLine>'
//	zetronctl logon  -acs 10.0.5.21:22025 -user johnsmith        (password from ZETRON_PASSWORD)
//	zetronctl events -nms 10.0.5.10:30203 -sub CallData:All -sub Cli:Radio:1-100
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/automax/backend/pkg/zetron/acs"
	"github.com/automax/backend/pkg/zetron/frame"
	"github.com/automax/backend/pkg/zetron/messages"
	"github.com/automax/backend/pkg/zetron/nms"
	"github.com/automax/backend/pkg/zetron/transport"
)

type subList []messages.Subscription

func (s *subList) String() string { return fmt.Sprint(*s) }
func (s *subList) Set(v string) error {
	parts := strings.SplitN(v, ":", 3)
	if len(parts) < 2 {
		return errors.New("use Name:Category[:resources], e.g. CallData:All or Cli:Radio:1-100")
	}
	sub := messages.Subscription{Name: parts[0], Category: parts[1]}
	if len(parts) == 3 {
		sub.Resources = parts[2]
	}
	*s = append(*s, sub)
	return nil
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: zetronctl <status|send|logon|events> [flags]
  status  -acs host:port                     show console status
  send    -acs host:port '<Xml>...</Xml>'    send one console command and print the reply
  logon   -acs host:port -user NAME [-profile P] [-screen S] [-wait]   (password from ZETRON_PASSWORD)
  events  -nms host:port -sub Name:Category[:resources] ...           print Surveyor events
common flags: -encoding utf16le|utf16be|utf8  -timeout 15s`)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	acsAddr := fs.String("acs", "", "console address host:port")
	nmsAddr := fs.String("nms", "", "Surveyor address host:port")
	enc := fs.String("encoding", "utf16le", "payload encoding")
	timeout := fs.Duration("timeout", 15*time.Second, "request timeout")
	user := fs.String("user", "", "operator log-on name")
	profile := fs.String("profile", "", "operator profile")
	screen := fs.String("screen", "", "console screen")
	wait := fs.Bool("wait", false, "after logon, wait until the console is online")
	var subs subList
	fs.Var(&subs, "sub", "subscription Name:Category[:resources] (repeatable)")
	_ = fs.Parse(os.Args[2:])

	encoding, err := frame.ParseEncoding(*enc)
	check(err)
	topts := transport.Options{Encoding: encoding}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "status", "send", "logon":
		if *acsAddr == "" {
			usage()
		}
		dctx, cancel := context.WithTimeout(ctx, *timeout)
		defer cancel()
		c, err := acs.Dial(dctx, *acsAddr, acs.Options{Transport: topts, Requester: "zetronctl", Timeout: *timeout,
			OnFault: func(f *messages.Fault) { fmt.Println("unsolicited:", f) }})
		check(err)
		defer c.Close()
		switch cmd {
		case "status":
			printStatus(c.Status(dctx))
		case "send":
			if fs.NArg() != 1 {
				usage()
			}
			name, req, err := messages.DecodeRequest(fs.Arg(0))
			check(err)
			if name == "ConsoleStatus" {
				printStatus(c.Status(dctx))
				return
			}
			check(c.Do(dctx, req))
			fmt.Println("SuccessResponse")
		case "logon":
			if *user == "" {
				usage()
			}
			check(c.LogOn(dctx, *user, os.Getenv("ZETRON_PASSWORD"), *profile, *screen))
			fmt.Println("logged on")
			if *wait {
				wctx, wcancel := context.WithTimeout(ctx, 10*time.Minute)
				defer wcancel()
				printStatus(c.WaitOnline(wctx, 5*time.Second))
			}
		}
	case "events":
		if *nmsAddr == "" || len(subs) == 0 {
			usage()
		}
		topts.OnState = func(s transport.State, err error) {
			if err != nil {
				fmt.Fprintf(os.Stderr, "[%s] %s: %v\n", time.Now().Format(time.TimeOnly), s, err)
			} else {
				fmt.Fprintf(os.Stderr, "[%s] %s\n", time.Now().Format(time.TimeOnly), s)
			}
		}
		f := nms.New(*nmsAddr, nms.Options{Transport: topts, Subscriptions: subs, Requester: "zetronctl",
			OnError: func(err error, raw string) { fmt.Fprintf(os.Stderr, "unparsed: %v\n%s\n", err, raw) }})
		f.Start(ctx)
		defer f.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-f.Events():
				if !ok {
					return
				}
				fmt.Printf("[%s] %s resource=%s/%s\n%s\n\n", ev.Received.Format(time.TimeOnly), ev.Name(),
					ev.Header.Resource.Category, ev.Header.Resource.ID, ev.Raw)
			}
		}
	default:
		usage()
	}
}

func printStatus(st *messages.StatusResponse, err error) {
	check(err)
	fmt.Println("status:", st.ConsoleStatus.Status)
	for _, l := range st.ConsoleStatus.Selected {
		fmt.Printf("selected %s: %s\n", l.Type, l.Value)
	}
	for _, l := range st.ConsoleStatus.Monitored {
		fmt.Printf("monitored %s: %s\n", l.Type, l.Value)
	}
}

func check(err error) {
	if err == nil {
		return
	}
	var f *messages.Fault
	if errors.As(err, &f) {
		fmt.Fprintln(os.Stderr, "FaultResponse:", f)
	} else {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	os.Exit(1)
}
