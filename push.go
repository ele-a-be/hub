package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

type pushNotification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag,omitempty"`
}

type pushService struct {
	store *Store
	cfg   config
}

func (p *pushService) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/push/key", auth.RequireAuth(p.handleKey))
	mux.HandleFunc("POST /api/push/subscribe", auth.RequireAuth(p.handleSubscribe))
	mux.HandleFunc("POST /api/push/unsubscribe", auth.RequireAuth(p.handleUnsubscribe))
	mux.HandleFunc("POST /api/push/test", auth.RequireAuth(p.handleTest))
}

func (p *pushService) handleKey(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"public_key":    p.store.PushPublicKey(),
		"subscriptions": p.store.PushCount(),
	})
}

func (p *pushService) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	var sub webpush.Subscription
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&sub); err != nil {
		writeError(w, http.StatusBadRequest, "invalid push subscription")
		return
	}
	if !strings.HasPrefix(sub.Endpoint, "https://") || sub.Keys.P256dh == "" || sub.Keys.Auth == "" {
		writeError(w, http.StatusBadRequest, "incomplete push subscription")
		return
	}
	count, err := p.store.AddPushSubscription(sub, truncate(r.UserAgent(), 160))
	if err != nil {
		log.Printf("push: store subscription: %v", err)
		writeError(w, http.StatusInternalServerError, "unable to store push subscription")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscriptions": count})
}

func (p *pushService) handleUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil || body.Endpoint == "" {
		writeError(w, http.StatusBadRequest, "endpoint is required")
		return
	}
	count, err := p.store.RemovePushSubscription(body.Endpoint)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to remove push subscription")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscriptions": count})
}

func (p *pushService) handleTest(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	sent, failed, total := p.send(ctx, pushNotification{
		Title: "ele-a-be Hub",
		Body:  "Web Push is working. The control plane can reach this device.",
		URL:   "/",
		Tag:   "hub-test",
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":          sent,
		"failed":        failed,
		"subscriptions": total,
	})
}

func (p *pushService) send(ctx context.Context, notification pushNotification) (sent, failed, total int) {
	subscriptions := p.store.PushSubscriptions()
	total = len(subscriptions)
	payload, err := json.Marshal(notification)
	if err != nil {
		return 0, total, total
	}
	publicKey := p.store.PushPublicKey()
	privateKey := p.store.PushPrivateKey()
	for _, record := range subscriptions {
		resp, err := webpush.SendNotificationWithContext(ctx, payload, &record.Subscription, &webpush.Options{
			Subscriber:      "mailto:" + p.cfg.alertEmail,
			TTL:             3600,
			Urgency:         webpush.UrgencyHigh,
			VAPIDPublicKey:  publicKey,
			VAPIDPrivateKey: privateKey,
			AuthScheme:      webpush.WebPush,
			Topic:           notification.Tag,
		})
		if err != nil {
			log.Printf("push: send: %v", err)
			failed++
			continue
		}
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			sent++
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
			failed++
			if _, err := p.store.RemovePushSubscription(record.Subscription.Endpoint); err != nil {
				log.Printf("push: prune subscription: %v", err)
			}
		default:
			log.Printf("push: endpoint returned HTTP %d", resp.StatusCode)
			failed++
		}
	}
	return sent, failed, total
}
