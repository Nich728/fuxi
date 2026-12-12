package reminders

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// TTL is how long a push service keeps an undelivered reminder (a phone
// that's off): after that the day's reminder is no longer useful.
const TTL = 6 * time.Hour

// WebPush sends messages with VAPID (RFC 8292) through the browser's push
// service. The payload is encrypted for the browser (RFC 8291), so the push
// service can't read it.
type WebPush struct {
	PublicKey  string // base64url, also given to browsers
	PrivateKey string // base64url; secret
	Subject    string // a contact for the push service: https:// URL or mailto:
	Client     *http.Client
}

// Send delivers m to one browser.
func (w WebPush) Send(ctx context.Context, to Target, m Message) error {
	payload, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode message: %w", err)
	}
	client := w.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload,
		&webpush.Subscription{Endpoint: to.Endpoint, Keys: webpush.Keys{P256dh: to.P256dh, Auth: to.Auth}},
		&webpush.Options{
			HTTPClient: client, Subscriber: w.Subject,
			VAPIDPublicKey: w.PublicKey, VAPIDPrivateKey: w.PrivateKey,
			TTL: int(TTL.Seconds()), Urgency: webpush.UrgencyNormal, Topic: m.Tag,
		})
	if err != nil {
		return fmt.Errorf("push: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode >= 300:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("push service returned %d: %s", resp.StatusCode, body)
	}
	return nil
}

// GenerateKeys returns a new VAPID key pair (base64url), for `fuxi vapid`.
func GenerateKeys() (private, public string, err error) {
	return webpush.GenerateVAPIDKeys()
}
