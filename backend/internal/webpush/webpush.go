package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"oci-monitor-anything/internal/prober"
	"oci-monitor-anything/internal/store"
)

const (
	settingVAPIDPub  = "vapid_public_key"
	settingVAPIDPriv = "vapid_private_key"
	defaultSubject   = "mailto:alerts@oci-monitor-anything.local"
)

// ErrSubscriptionGone signals the push service returned HTTP 404 or 410 and the subscription should be deleted.
var ErrSubscriptionGone = errors.New("push subscription expired or gone")

// NotificationPayload is delivered as JSON to the PWA Service Worker push handler.
type NotificationPayload struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Severity string `json:"severity,omitempty"`
	NodeID   string `json:"node_id,omitempty"`
	Tag      string `json:"tag,omitempty"`
	URL      string `json:"url,omitempty"`
	TS       int64  `json:"ts,omitempty"`
}

// Service manages VAPID keys, browser subscriptions, and RFC 8291 encrypted push delivery using pure Go stdlib.
type Service struct {
	store      *store.Store
	privKey    *ecdsa.PrivateKey
	pubKeyB64  string
	subject    string
	httpClient *http.Client
}

// NewService loads or generates persistent VAPID P-256 keys in SQLite and prepares a Web Push sender.
func NewService(st *store.Store, subject string) (*Service, error) {
	if st == nil {
		return nil, fmt.Errorf("store is required")
	}
	if strings.TrimSpace(subject) == "" {
		subject = defaultSubject
	}

	pubB64, okPub := st.GetSetting(settingVAPIDPub)
	privB64, okPriv := st.GetSetting(settingVAPIDPriv)

	var privKey *ecdsa.PrivateKey
	var err error
	if okPub && okPriv && pubB64 != "" && privB64 != "" {
		privKey, pubB64, err = loadVAPIDKeys(privB64)
	}
	if privKey == nil || err != nil {
		privKey, pubB64, privB64, err = generateVAPIDKeys()
		if err != nil {
			return nil, fmt.Errorf("generate vapid keys: %w", err)
		}
		if err := st.SetSetting(settingVAPIDPub, pubB64); err != nil {
			return nil, err
		}
		if err := st.SetSetting(settingVAPIDPriv, privB64); err != nil {
			return nil, err
		}
	}

	return &Service{
		store:     st,
		privKey:   privKey,
		pubKeyB64: pubB64,
		subject:   subject,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// PublicKey returns the URL-safe base64-encoded uncompressed P-256 VAPID public key (applicationServerKey).
func (s *Service) PublicKey() string {
	if s == nil {
		return ""
	}
	return s.pubKeyB64
}

// ValidateSubscription checks that the browser push endpoint and ECDH/auth keys are structurally valid and SSRF-safe.
func ValidateSubscription(endpoint, p256dh, auth string) error {
	endpoint = strings.TrimSpace(endpoint)
	if !strings.HasPrefix(endpoint, "https://") {
		return fmt.Errorf("push endpoint must use https://")
	}
	if len(endpoint) > 2048 {
		return fmt.Errorf("push endpoint is too long")
	}
	if err := prober.ValidateTargetURL(endpoint); err != nil {
		return fmt.Errorf("push endpoint rejected: %w", err)
	}
	pubBytes, err := decodeB64URL(p256dh)
	if err != nil || len(pubBytes) != 65 || pubBytes[0] != 0x04 {
		return fmt.Errorf("invalid p256dh public key")
	}
	if _, err := ecdh.P256().NewPublicKey(pubBytes); err != nil {
		return fmt.Errorf("invalid P-256 curve point: %w", err)
	}
	authBytes, err := decodeB64URL(auth)
	if err != nil || len(authBytes) < 16 {
		return fmt.Errorf("invalid push auth secret")
	}
	return nil
}

// Broadcast sends a notification to all active browser subscriptions and auto-prunes expired (404/410) entries.
func (s *Service) Broadcast(ctx context.Context, payload NotificationPayload) (sent int, failed int) {
	if s == nil || s.store == nil {
		return 0, 0
	}
	subs, err := s.store.ListPushSubscriptions()
	if err != nil || len(subs) == 0 {
		return 0, 0
	}
	if payload.TS == 0 {
		payload.TS = time.Now().Unix()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, len(subs)
	}
	urgency := "normal"
	if payload.Severity == "critical" {
		urgency = "high"
	}
	for _, sub := range subs {
		err := s.SendRaw(ctx, sub, raw, urgency)
		if err == nil {
			sent++
			continue
		}
		if errors.Is(err, ErrSubscriptionGone) {
			_ = s.store.DeletePushSubscription(sub.Endpoint)
		}
		failed++
	}
	return sent, failed
}

// SendRaw encrypts payload per RFC 8291 (aes128gcm) and delivers it with a VAPID ES256 Authorization header.
func (s *Service) SendRaw(ctx context.Context, sub store.PushSubscription, plaintext []byte, urgency string) error {
	if err := ValidateSubscription(sub.Endpoint, sub.P256DH, sub.Auth); err != nil {
		return err
	}
	return s.sendToURL(ctx, sub.Endpoint, sub.P256DH, sub.Auth, plaintext, urgency)
}

func (s *Service) sendToURL(ctx context.Context, endpoint, p256dhB64, authB64 string, plaintext []byte, urgency string) error {
	uaPub, err := decodeB64URL(p256dhB64)
	if err != nil {
		return fmt.Errorf("decode p256dh: %w", err)
	}
	authSecret, err := decodeB64URL(authB64)
	if err != nil {
		return fmt.Errorf("decode auth: %w", err)
	}

	body, err := EncryptRFC8291(uaPub, authSecret, plaintext)
	if err != nil {
		return fmt.Errorf("encrypt payload: %w", err)
	}

	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid endpoint url")
	}
	aud := u.Scheme + "://" + u.Host
	jwt, err := SignVAPIDJWT(s.privKey, aud, s.subject, time.Now().Add(12*time.Hour))
	if err != nil {
		return fmt.Errorf("sign vapid jwt: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", fmt.Sprintf("vapid t=%s, k=%s", jwt, s.pubKeyB64))
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "3600")
	if urgency != "" {
		req.Header.Set("Urgency", urgency)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return ErrSubscriptionGone
	}
	return fmt.Errorf("push service returned HTTP %d", resp.StatusCode)
}

// EncryptRFC8291 encrypts plaintext according to RFC 8291 + RFC 8188 (Content-Encoding: aes128gcm).
func EncryptRFC8291(uaPublic, authSecret, plaintext []byte) ([]byte, error) {
	if len(uaPublic) != 65 || uaPublic[0] != 0x04 {
		return nil, fmt.Errorf("uaPublic must be 65-byte uncompressed P-256 point")
	}
	if len(authSecret) < 16 {
		return nil, fmt.Errorf("authSecret must be at least 16 bytes")
	}

	uaPubKey, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, fmt.Errorf("parse uaPublic: %w", err)
	}
	asPrivKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ephemeral ecdh key: %w", err)
	}
	asPublic := asPrivKey.PublicKey().Bytes()

	ecdhSecret, err := asPrivKey.ECDH(uaPubKey)
	if err != nil {
		return nil, fmt.Errorf("ecdh shared secret: %w", err)
	}

	// RFC 8291 Section 3.3: key_info = "WebPush: info\x00" || ua_public || as_public
	keyInfo := make([]byte, 0, 14+len(uaPublic)+len(asPublic))
	keyInfo = append(keyInfo, []byte("WebPush: info\x00")...)
	keyInfo = append(keyInfo, uaPublic...)
	keyInfo = append(keyInfo, asPublic...)

	ikm, err := hkdf.Key(sha256.New, ecdhSecret, authSecret, string(keyInfo), 32)
	if err != nil {
		return nil, fmt.Errorf("hkdf ikm: %w", err)
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, fmt.Errorf("hkdf cek: %w", err)
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, fmt.Errorf("hkdf nonce: %w", err)
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// RFC 8188 final record delimiter byte 0x02
	padded := make([]byte, len(plaintext)+1)
	copy(padded, plaintext)
	padded[len(plaintext)] = 0x02

	ciphertext := gcm.Seal(nil, nonce, padded, nil)

	// RFC 8188 header: salt(16) || rs(4, BE) || idlen(1) || as_public(65)
	const recordSize uint32 = 4096
	out := make([]byte, 0, 16+4+1+len(asPublic)+len(ciphertext))
	out = append(out, salt...)
	var rsBuf [4]byte
	binary.BigEndian.PutUint32(rsBuf[:], recordSize)
	out = append(out, rsBuf[:]...)
	out = append(out, byte(len(asPublic)))
	out = append(out, asPublic...)
	out = append(out, ciphertext...)
	return out, nil
}

// SignVAPIDJWT signs an RFC 8292 ES256 JWT for the given push service origin (aud).
func SignVAPIDJWT(priv *ecdsa.PrivateKey, aud, sub string, exp time.Time) (string, error) {
	hdrBytes, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	clmBytes, _ := json.Marshal(map[string]interface{}{
		"aud": aud,
		"exp": exp.Unix(),
		"sub": sub,
	})
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(hdrBytes) + "." + enc.EncodeToString(clmBytes)
	digest := sha256.Sum256([]byte(signingInput))

	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + enc.EncodeToString(sig), nil
}

func generateVAPIDKeys() (*ecdsa.PrivateKey, string, string, error) {
	ecdhPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", "", err
	}
	privBytes := ecdhPriv.Bytes()
	pubBytes := ecdhPriv.PublicKey().Bytes()
	ecdsaPriv, err := rawToECDSA(privBytes, pubBytes)
	if err != nil {
		return nil, "", "", err
	}
	return ecdsaPriv,
		base64.RawURLEncoding.EncodeToString(pubBytes),
		base64.RawURLEncoding.EncodeToString(privBytes),
		nil
}

func loadVAPIDKeys(privB64 string) (*ecdsa.PrivateKey, string, error) {
	privBytes, err := decodeB64URL(privB64)
	if err != nil || len(privBytes) != 32 {
		return nil, "", fmt.Errorf("invalid stored vapid private key")
	}
	ecdhPriv, err := ecdh.P256().NewPrivateKey(privBytes)
	if err != nil {
		return nil, "", err
	}
	pubBytes := ecdhPriv.PublicKey().Bytes()
	ecdsaPriv, err := rawToECDSA(privBytes, pubBytes)
	if err != nil {
		return nil, "", err
	}
	return ecdsaPriv, base64.RawURLEncoding.EncodeToString(pubBytes), nil
}

func rawToECDSA(privBytes, pubBytes []byte) (*ecdsa.PrivateKey, error) {
	if len(privBytes) != 32 || len(pubBytes) != 65 || pubBytes[0] != 0x04 {
		return nil, fmt.Errorf("invalid P-256 key lengths")
	}
	x := new(big.Int).SetBytes(pubBytes[1:33])
	y := new(big.Int).SetBytes(pubBytes[33:65])
	d := new(big.Int).SetBytes(privBytes)
	return &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     x,
			Y:     y,
		},
		D: d,
	}, nil
}

func decodeB64URL(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "=")
	return base64.RawURLEncoding.DecodeString(s)
}
