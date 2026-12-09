package app

// Her channels (docs/design/channels.md): a plugin whose plugin.yaml says `channel: NAME` carries one messaging
// channel's transport (Telegram's Bot API, WhatsApp's…); her side of it is the chat package, once for every channel:
// the messages kept in her own store (chat.db beside her log), whom she answers, throttling, her answers through her
// task runner, chat_read for her tasks, her screens' events and each channel's settings.
//
// Its plugin tells her a message arrived — a module through its chat_in facility, a process by posting the chat_in
// action ({"token", "msg"}) — and she sends through its /chat/send route (POST {"chat", "text", "reply_to"} → {"id"};
// /chat/typing {"chat"} where the channel shows it). Her cards' actions: chat_state {"channel"} (its state on her
// screens' stream, as its plugin's chat_state event) and chat_set {"channel", …} (its settings).
//
// The WhatsApp process plugin (process: channel: whatsapp) keeps its own side as before (remoteWhatsApp); a WhatsApp
// module (module: channel: whatsapp) is on this layer, and her settings' WhatsApp card still reaches its /whatsapp/….

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/nina-ai-dev/nina-live/chat"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// onLayer: a plugin's channel is on her channel layer (any channel module; a process with any channel but the
// WhatsApp process's own).
func onLayer(proc Process) bool {
	return proc.Channel != "" && (proc.Wasm != "" || proc.Channel != "whatsapp")
}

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
	h, err := chat.Open(path, chat.Hooks{Task: p.task, Logf: p.logf,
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
	if p.tool != nil {
		t = p.tool(t)
	}
	return []tasks.Tool{t}
}

// chatAction: her cards' chat_state and chat_set, and a process's chat_in (its token says which plugin).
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
