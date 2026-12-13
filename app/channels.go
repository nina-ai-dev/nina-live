package app

// Her channels (docs/design/channels.md): a plugin whose plugin.yaml says `channel: NAME` carries one messaging
// channel's transport (Telegram's Bot API, WhatsApp's…); her side of it is the chat package, once for every channel:
// the messages kept in her own store (chat.db beside her log), whom she answers, throttling, her answers through her
// task runner, chat_read for her tasks, her screens' events and each channel's settings.
//
// Its plugin tells her a message arrived — through its chat_in facility (or the chat_in action, {"token", "msg"}, its
// token saying which plugin) — and she sends through its /chat/send route (POST {"chat", "text", "reply_to"} → {"id"};
// /chat/typing {"chat"} where the channel shows it). Her cards' actions: chat_state {"channel"} (its state on her
// screens' stream, as its plugin's chat_state event) and chat_set {"channel", …} (its settings).
//
// A WhatsApp module (module: channel: whatsapp) is on this layer too, and her settings' WhatsApp card reaches its
// /whatsapp/… (remoteWhatsApp).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/chat"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// onLayer: a plugin's channel is on her channel layer (every channel module's).
func onLayer(proc Process) bool { return proc.Channel != "" }

// chatHub is her channels' hub, opened at the first channel plugin (none: no chat.db made).
func (p *procs) chatHub() (*chat.Hub, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.chat != nil {
		return p.chat, nil
	}
	path := p.chatPath
	if path == "" {
		path = filepath.Join(filepath.Dir(p.data), "chat.db")
	}
	h, err := chat.Open(path, chat.Hooks{Task: p.task, Logf: p.logf, Confirm: p.confirmFrom,
		Event: func(plugin, kind string, data map[string]any) {
			if p.event == nil {
				return
			}
			w := map[string]any{}
			for k, v := range data {
				w[k] = v
			}
			w["plugin"], w["event"] = plugin, kind
			p.event("plugin", w) // her panel streams it always; the channel's card listens for its plugin's events
			if kind == "chat" {
				if ch, _ := data["channel"].(string); ch != "" {
					p.event(ch, screenChats(data)) // her screens' chat card (nina-chat-card): its channel's kind, kept for a page loading
				}
			}
		},
		Strain: func(err error) {
			if p.strain != nil {
				p.strain(err)
			}
		}})
	if err != nil {
		return nil, err
	}
	p.chat = h
	return h, nil
}

// screenChats is the channel layer's "chat" event as her screens' chat card reads it (the process plugin's
// "whatsapp" event before it): each shown chat's messages with at in milliseconds, kind the message's type, to_her
// when it replies to her or names her. The maintainer's Pixel, 2026-12-09: with the WASM plugin no "whatsapp" event
// came, and her home screen's card said "WhatsApp is not linked yet" while connected.
func screenChats(data map[string]any) map[string]any {
	chats := []map[string]any{}
	in, _ := data["chats"].([]map[string]any)
	for _, c := range in {
		msgs := []map[string]any{}
		ms, _ := c["messages"].([]chat.Msg)
		for _, m := range ms {
			msgs = append(msgs, map[string]any{"id": m.ID, "at": m.At * 1000, "from": m.SenderName, "me": m.FromHer,
				"text": m.Text, "kind": m.Type, "to_her": m.ReplyToHer || m.MentionsHer})
		}
		chats = append(chats, map[string]any{"chat": c["chat"], "name": c["name"], "kind": c["kind"], "messages": msgs})
	}
	return map[string]any{"channel": data["channel"], "chats": chats, "answering": data["answering"]}
}

// attachChannel puts a channel plugin on her layer: what it tells comes in under its channel, her answers go out
// through it.
func (p *procs) attachChannel(name string, proc Process) {
	h, err := p.chatHub()
	if err == nil {
		err = h.Attach(proc.Channel, proc.ChannelTitle, name, &chatSender{p: p, name: name})
	}
	if err != nil {
		p.logf("plugin %s: its channel %s: %v", name, proc.Channel, err)
		return
	}
	p.mu.Lock()
	if p.channels == nil {
		p.channels = map[string]string{}
	}
	p.channels[name] = proc.Channel
	p.mu.Unlock()
	p.logf("plugin %s: her channel %s", name, proc.Channel)
	h.Screen(proc.Channel) // her screens' chat card, for a page loading now: the chats shown, or none
}

// screens tells her screens each attached channel's shown chats (her chat card's sticky event).
func (p *procs) screens() {
	p.mu.Lock()
	h := p.chat
	p.mu.Unlock()
	if h == nil {
		return
	}
	for _, ch := range h.Channels() {
		h.Screen(ch)
	}
}

// chatIn is a channel plugin's message to her (chat_in): what she did with it.
func (p *procs) chatIn(name, msg string) (string, error) {
	p.mu.Lock()
	ch, h := p.channels[name], p.chat
	p.mu.Unlock()
	if ch == "" || h == nil {
		return "", fmt.Errorf("chat_in: plugin %s carries no channel (plugin.yaml channel:)", name)
	}
	return h.In(ch, []byte(msg))
}

// chatTools: chat_read for her tasks, once a channel plugin is hers.
func (p *procs) chatTools() []tasks.Tool {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	h := p.chat
	p.mu.Unlock()
	if h == nil || len(h.Channels()) == 0 {
		return nil
	}
	rt := h.Tool()
	t := tasks.Tool{Name: rt.Name, Description: rt.Description, Parameters: rt.Parameters, Domain: "chat",
		Call: func(_ context.Context, a map[string]any) (string, string) { return "done", rt.Call(a) }}
	out := []tasks.Tool{t, p.chatSend(h)}
	if p.tool != nil {
		for i := range out {
			out[i] = p.tool(out[i])
		}
	}
	return out
}

// chatSend: chat_send, her own message to one of her groups or a person of her groups (chat.Hub To, her book:
// chat/book.go). A deed like any
// other (tell a group, tell a person): her rules judge it, and it goes at once only when the person asked for it in
// their own turn; else she asks them (her registry of held calls: core/confirm.go) and it goes on their yes.
func (p *procs) chatSend(h *chat.Hub) tasks.Tool {
	chans := strings.Join(h.Channels(), ", ")
	t := tasks.Tool{Name: "chat_send", Domain: "chat",
		Description: "Send a message of Nina's own on a messaging channel (" + chans + "): to everybody (one of her groups, " +
			"by its name) or to a person of one of her groups (by their name as the person said it, or the id she gave for " +
			"them when several answer to a name). Never to anybody else: not to someone in none of her groups. The person who asked is asked to confirm when they did not ask for exactly this.",
		Parameters: map[string]any{"type": "object", "required": []string{"to", "text"}, "properties": map[string]any{
			"channel": map[string]any{"type": "string", "description": "the channel (" + chans + "); leave it out for any"},
			"to":      map[string]any{"type": "string", "description": "the group's or the person's name, as the person said it; or the id (wa-…) of the one the person chose"},
			"text":    map[string]any{"type": "string", "description": "the message, as it is to be sent"}}},
		Call: nil}
	var call func(ctx context.Context, a map[string]any) (string, string)
	call = func(ctx context.Context, a map[string]any) (string, string) {
		ch, _ := a["channel"].(string)
		to, _ := a["to"].(string)
		text, _ := a["text"].(string)
		text = strings.TrimSpace(text)
		if text == "" {
			return "error", "text: the message to send"
		}
		target, err := h.To(ctx, strings.ToLower(strings.TrimSpace(ch)), to)
		if sev := (*chat.Several)(nil); errors.As(err, &sev) && p.which != nil { // which one: a card (core/which.go)
			c := personChoose{What: "which " + strings.TrimSpace(to)}
			for _, pp := range sev.People {
				o := struct {
					ID     string         `json:"id"`
					Label  string         `json:"label"`
					Detail string         `json:"detail"`
					Args   map[string]any `json:"args"`
				}{ID: pp.ID, Label: firstOf(pp.Name, "someone with no name"), Args: map[string]any{"to": pp.ID, "channel": pp.Channel}}
				var d []string
				if pp.Number != "" {
					d = append(d, pp.Number)
				}
				if len(pp.Groups) > 0 {
					d = append(d, "in "+strings.Join(pp.Groups, ", "))
				}
				o.Detail = strings.Join(d, ", ")
				c.Options = append(c.Options, o)
			}
			first := context.WithoutCancel(ctx)
			return offerChoose(p.which, "chat_send", c, a, func(args map[string]any) (string, error) {
				st, res := call(first, args)
				if st == "error" || st == "refused" {
					return "", fmt.Errorf("%s", res)
				}
				return res, nil
			})
		}
		if errors.Is(err, chat.ErrSeveral) {
			return "ask", "Not sent: " + err.Error() + ". Ask the person which one they mean, naming them as above."
		}
		if err != nil {
			return "refused", "Not sent: " + err.Error() + ". She writes only to her groups and to the people in them; say so."
		}
		class := "person"
		if target.Kind == chat.Group {
			class = "group"
		}
		done := func(bool) {}
		if p.judge != nil {
			var refusal string
			if done, refusal = p.judge("chat", "chat_send", "tell", class, forceOf(ctx, a)); refusal != "" {
				return "refused", refusal
			}
		}
		send := func() (string, error) {
			err := h.Post(context.WithoutCancel(ctx), target, text)
			done(err == nil)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("sent to %s", target.Name), nil
		}
		if p.confirm == nil {
			done(false)
			return "refused", "Not sent: nothing can confirm it here."
		}
		words, mine := "", false
		if p.turnOf != nil {
			words, mine = p.turnOf(tasks.TaskOf(ctx))
		}
		held := core.Held{ID: fmt.Sprintf("send-%d", time.Now().UnixNano()), Demander: "plugin", Plugin: "chat", Tool: "chat_send",
			Deed: "tell", Class: class, What: fmt.Sprintf("send %q to %s", firstWords(text, 120), target.Name),
			Requested: mine && core.NamesDeed(words, "tell"),
			Answer: func(choice string) (string, error) {
				if choice == core.ConfirmNo {
					done(false)
					return "not sent", nil
				}
				return send()
			}}
		switch p.confirm(held) {
		case "released":
			res, err := send()
			if err != nil {
				return "error", "Not sent: " + err.Error()
			}
			return "done", res
		case "asked":
			return "pending", "Not sent yet: she asks the person whether to send it; it goes on their yes."
		default:
			done(false)
			return "refused", "Not sent: her rules hold it."
		}
	}
	t.Call = call
	return t
}

// firstWords: s cut to n bytes at a word.
func firstWords(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if i := strings.LastIndex(s[:n], " "); i > 0 {
		return s[:i] + "…"
	}
	return s[:n] + "…"
}

// chatAction: her cards' chat_state and chat_set, and a plugin's chat_in action (its token says which plugin).
func (p *procs) chatAction(action, arg string) (bool, error) {
	switch action {
	case "chat_state", "chat_set":
		p.mu.Lock()
		h := p.chat
		p.mu.Unlock()
		return h.Action(action, arg)
	case "chat_in":
		var a struct {
			Token string          `json:"token"`
			Msg   json.RawMessage `json:"msg"`
		}
		if err := json.Unmarshal([]byte(arg), &a); err != nil {
			return true, fmt.Errorf("chat_in: JSON {token, msg} (%v)", err)
		}
		name := p.who(a.Token)
		if name == "" {
			return true, fmt.Errorf("chat_in: not a plugin of hers (its token)")
		}
		_, err := p.chatIn(name, string(a.Msg))
		return true, err
	}
	return false, nil
}

// chatSender is a channel plugin as she sends through it: its /chat/send and /chat/typing.
type chatSender struct {
	p    *procs
	name string
}

func (s *chatSender) Send(ctx context.Context, chat, text, replyTo string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := s.p.post(s.name, "/chat/send", map[string]string{"chat": chat, "text": text, "reply_to": replyTo}, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// Members: a group's members as the channel lists them (its /chat/members; a channel without it: an error, and her
// book takes who wrote there).
func (s *chatSender) Members(ctx context.Context, group string) ([]chat.Member, error) {
	var out struct {
		Members []chat.Member `json:"members"`
	}
	if err := s.p.post(s.name, "/chat/members", map[string]string{"group": group}, &out); err != nil {
		return nil, err
	}
	return out.Members, nil
}

func (s *chatSender) Typing(ctx context.Context, chat string) {
	done := make(chan struct{})
	go func() { // a typing sign is never worth her answer's wait
		defer close(done)
		s.p.post(s.name, "/chat/typing", map[string]string{"chat": chat}, nil)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	case <-ctx.Done():
	}
}
