// Command zetron-sim runs the Zetron simulator: the console CAD port
// (default :22025), the Surveyor CAD port (default :30203) and a control page
// (default 127.0.0.1:8099) to raise calls and events.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/automax/backend/pkg/zetron/frame"
	"github.com/automax/backend/pkg/zetron/messages"
	"github.com/automax/backend/pkg/zetron/simulator"
	"github.com/joho/godotenv"
)

//go:embed page.html
var page []byte

func main() {
	// Defaults come from the environment (and ./.env, like the backend), so
	// one .env configures both Automax and the simulator. Flags still win.
	_ = godotenv.Load()
	acsAddr := flag.String("acs", env("ZETRON_SIM_ACS_ADDR", ":22025"), "console (ACS) CAD listen address (ZETRON_SIM_ACS_ADDR)")
	nmsAddr := flag.String("nms", env("ZETRON_SIM_NMS_ADDR", ":30203"), "Surveyor (NMS) CAD listen address (ZETRON_SIM_NMS_ADDR)")
	httpAddr := flag.String("http", env("ZETRON_SIM_HTTP_ADDR", "127.0.0.1:8099"), "control page listen address (ZETRON_SIM_HTTP_ADDR)")
	enc := flag.String("encoding", env("ZETRON_SIM_ENCODING", env("ZETRON_ENCODING", "utf16le")), "payload encoding: utf16le, utf16be or utf8 (ZETRON_SIM_ENCODING, else ZETRON_ENCODING)")
	console := flag.Int("console", envInt("ZETRON_SIM_CONSOLE", 1), "console number this endpoint represents (ZETRON_SIM_CONSOLE)")
	onlineDelay := flag.Duration("online-delay", envDuration("ZETRON_SIM_ONLINE_DELAY", 3*time.Second), "time from ConsoleLogOn to online (ZETRON_SIM_ONLINE_DELAY)")
	requireOnline := flag.Bool("require-online", envBool("ZETRON_SIM_REQUIRE_ONLINE", false), "refuse commands until the console is online (ZETRON_SIM_REQUIRE_ONLINE)")
	noEcho := flag.Bool("no-echo-ids", envBool("ZETRON_SIM_NO_ECHO_IDS", false), "do not echo request ids on replies (ZETRON_SIM_NO_ECHO_IDS)")
	replyDelay := flag.Duration("reply-delay", envDuration("ZETRON_SIM_REPLY_DELAY", 0), "delay before each console reply, to test timeouts (ZETRON_SIM_REPLY_DELAY)")
	tz := flag.String("tz", env("ZETRON_SIM_TZ", "Asia/Riyadh"), "Acom time zone for EventTime (ZETRON_SIM_TZ)")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	encoding, err := frame.ParseEncoding(*enc)
	if err != nil {
		fatal(log, err)
	}
	loc, err := time.LoadLocation(*tz)
	if err != nil {
		fatal(log, err)
	}
	echo := !*noEcho
	sim := simulator.New(simulator.Options{
		Encoding: encoding, ConsoleNumber: *console, OnlineDelay: *onlineDelay,
		RequireOnline: *requireOnline, EchoIDs: &echo, ReplyDelay: *replyDelay, TimeZone: loc, Logger: log,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a, n, err := sim.Listen(ctx, *acsAddr, *nmsAddr)
	if err != nil {
		fatal(log, err)
	}

	srv := &http.Server{Addr: *httpAddr, Handler: routes(sim), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fatal(log, err)
		}
	}()
	log.Info("zetron simulator running", "acs", a.String(), "nms", n.String(), "page", "http://"+*httpAddr+"/",
		"encoding", encoding.String(), "console", *console)
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	sim.Close()
}

func fatal(log *slog.Logger, err error) {
	log.Error("zetron-sim", "err", err)
	os.Exit(1)
}

func routes(sim *simulator.Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
	})
	mux.HandleFunc("GET /__sim/state", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]any{
			"console_online": sim.ConsoleOnline(), "console_clients": sim.ConsoleClients(), "subscribers": sim.Subscribers(), "active_calls": sim.ActiveCalls(),
		})
	})
	mux.HandleFunc("GET /__sim/log", func(w http.ResponseWriter, r *http.Request) {
		after, _ := strconv.Atoi(r.URL.Query().Get("after"))
		entries := sim.Log(after)
		if entries == nil {
			entries = []simulator.LogEntry{}
		}
		reply(w, http.StatusOK, entries)
	})
	mux.HandleFunc("POST /__sim/calls", func(w http.ResponseWriter, r *http.Request) {
		var spec simulator.CallSpec
		if !decode(w, r, &spec) {
			return
		}
		ref, err := sim.StartCall(spec)
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		reply(w, http.StatusOK, map[string]string{"reference": ref})
	})
	for action, fn := range map[string]func(string) error{"answer": sim.AnswerCall, "end": sim.EndCall, "miss": sim.MissCall} {
		mux.HandleFunc("POST /__sim/calls/"+action, func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Reference string `json:"reference"`
			}
			if !decode(w, r, &body) {
				return
			}
			if err := fn(body.Reference); err != nil {
				reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
				return
			}
			reply(w, http.StatusOK, map[string]string{"status": action})
		})
	}
	mux.HandleFunc("POST /__sim/cli", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Resource, Category, Number, Type string }
		if !decode(w, r, &b) {
			return
		}
		reply(w, http.StatusOK, map[string]int{"delivered": sim.EmitCli(b.Resource, b.Category, b.Number, b.Type)})
	})
	mux.HandleFunc("POST /__sim/ptt", func(w http.ResponseWriter, r *http.Request) {
		var p messages.PTT
		if !decode(w, r, &p) {
			return
		}
		reply(w, http.StatusOK, map[string]int{"delivered": sim.EmitPTT(p)})
	})
	mux.HandleFunc("POST /__sim/fault", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Type, Message string }
		if !decode(w, r, &b) {
			return
		}
		sim.SendUnsolicitedFault(b.Type, b.Message)
		reply(w, http.StatusOK, map[string]string{"status": "sent"})
	})
	mux.HandleFunc("POST /__sim/fail-next", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Root, Type, Message string }
		if !decode(w, r, &b) {
			return
		}
		if b.Root == "" {
			reply(w, http.StatusBadRequest, map[string]string{"error": "root is required"})
			return
		}
		sim.FailNext(b.Root, b.Type, b.Message)
		reply(w, http.StatusOK, map[string]string{"status": "armed"})
	})
	mux.HandleFunc("POST /__sim/drop", func(w http.ResponseWriter, _ *http.Request) {
		sim.DropConnections()
		reply(w, http.StatusOK, map[string]string{"status": "dropped"})
	})
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := dec.Decode(v); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("invalid JSON: %v", err)})
		return false
	}
	return true
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return v
	}
	return def
}
