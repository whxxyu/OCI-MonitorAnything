package webpush

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"oci-monitor-anything/internal/store"
)

func TestEncryptRFC8291RoundTrip(t *testing.T) {
	// Generate simulated browser subscriber keypair + 16-byte auth secret
	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("gen subscriber key: %v", err)
	}
	uaPub := uaPriv.PublicKey().Bytes()
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)

	want := []byte(`{"title":"High RAM on oracle-id","body":"RAM at 92.4%","severity":"warning"}`)
	encrypted, err := EncryptRFC8291(uaPub, authSecret, want)
	if err != nil {
		t.Fatalf("EncryptRFC8291: %v", err)
	}

	// Simulate browser RFC 8188 + RFC 8291 decryption
	if len(encrypted) < 16+4+1+65+17 {
		t.Fatalf("encrypted body too short: %d", len(encrypted))
	}
	salt := encrypted[0:16]
	rs := binary.BigEndian.Uint32(encrypted[16:20])
	if rs != 4096 {
		t.Fatalf("unexpected record size: %d", rs)
	}
	idLen := int(encrypted[20])
	if idLen != 65 {
		t.Fatalf("unexpected idLen: %d", idLen)
	}
	asPubBytes := encrypted[21 : 21+idLen]
	ciphertext := encrypted[21+idLen:]

	asPubKey, err := ecdh.P256().NewPublicKey(asPubBytes)
	if err != nil {
		t.Fatalf("parse asPub: %v", err)
	}
	shared, err := uaPriv.ECDH(asPubKey)
	if err != nil {
		t.Fatalf("ecdh: %v", err)
	}
	keyInfo := append([]byte("WebPush: info\x00"), uaPub...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, string(keyInfo), 32)
	if err != nil {
		t.Fatalf("hkdf ikm: %v", err)
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		t.Fatalf("hkdf cek: %v", err)
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		t.Fatalf("hkdf nonce: %v", err)
	}
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plainPadded, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("gcm decrypt failed: %v", err)
	}
	if len(plainPadded) == 0 || plainPadded[len(plainPadded)-1] != 0x02 {
		t.Fatalf("missing RFC 8188 0x02 final delimiter")
	}
	got := plainPadded[:len(plainPadded)-1]
	if string(got) != string(want) {
		t.Fatalf("decrypted mismatch:\n got: %s\nwant: %s", got, want)
	}
}

func TestVAPIDJWTSignAndVerify(t *testing.T) {
	priv, pubB64, _, err := generateVAPIDKeys()
	if err != nil {
		t.Fatalf("generateVAPIDKeys: %v", err)
	}
	token, err := SignVAPIDJWT(priv, "https://fcm.googleapis.com", defaultSubject, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("SignVAPIDJWT: %v", err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3 JWT segments, got %d", len(parts))
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		t.Fatalf("invalid raw ES256 signature length: %d", len(sig))
	}
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(&priv.PublicKey, digest[:], r, s) {
		t.Fatal("VAPID ES256 JWT signature failed verification")
	}

	pubBytes, _ := decodeB64URL(pubB64)
	if len(pubBytes) != 65 || pubBytes[0] != 0x04 {
		t.Fatalf("expected 65-byte uncompressed VAPID pubkey, got %d", len(pubBytes))
	}
	var claims map[string]interface{}
	clmRaw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	if err := json.Unmarshal(clmRaw, &claims); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	if claims["aud"] != "https://fcm.googleapis.com" {
		t.Fatalf("unexpected aud: %v", claims["aud"])
	}
}

func TestValidateSubscriptionSSRFGuard(t *testing.T) {
	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	p256dh := base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	auth := base64.RawURLEncoding.EncodeToString(make([]byte, 16))

	badURLs := []string{
		"http://fcm.googleapis.com/fcm/send/abc",
		"https://127.0.0.1/push",
		"https://169.254.169.254/opc/v2/instance/",
		"https://10.0.0.5/internal",
	}
	for _, u := range badURLs {
		if err := ValidateSubscription(u, p256dh, auth); err == nil {
			t.Fatalf("expected SSRF/scheme rejection for %s", u)
		}
	}
	if err := ValidateSubscription("https://updates.push.services.mozilla.com/wpush/v2/test", "bad-key", auth); err == nil {
		t.Fatal("expected rejection for malformed p256dh")
	}
}

func TestServicePersistenceAndGoneHandling(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "push.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc1, err := NewService(st, "")
	if err != nil {
		t.Fatalf("NewService 1: %v", err)
	}
	svc2, err := NewService(st, "")
	if err != nil {
		t.Fatalf("NewService 2: %v", err)
	}
	if svc1.PublicKey() == "" || svc1.PublicKey() != svc2.PublicKey() {
		t.Fatalf("expected persisted VAPID public key across restarts")
	}

	// Verify HTTP delivery & 410 Gone detection against local httptest server
	var gotAuth, gotEnc string
	var gotBodyLen int
	statusToReturn := http.StatusCreated
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotEnc = r.Header.Get("Content-Encoding")
		b, _ := io.ReadAll(r.Body)
		gotBodyLen = len(b)
		w.WriteHeader(statusToReturn)
	}))
	defer srv.Close()

	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	p256dh := base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	auth := base64.RawURLEncoding.EncodeToString(make([]byte, 16))

	if err := svc1.sendToURL(context.Background(), srv.URL+"/push/1", p256dh, auth, []byte(`{"title":"ok"}`), "high"); err != nil {
		t.Fatalf("sendToURL 201 failed: %v", err)
	}
	if !strings.HasPrefix(gotAuth, "vapid t=") || gotEnc != "aes128gcm" || gotBodyLen < 90 {
		t.Fatalf("unexpected push headers/body: auth=%q enc=%q len=%d", gotAuth, gotEnc, gotBodyLen)
	}

	statusToReturn = http.StatusGone
	if err := svc1.sendToURL(context.Background(), srv.URL+"/push/1", p256dh, auth, []byte(`{"title":"gone"}`), "normal"); err != ErrSubscriptionGone {
		t.Fatalf("expected ErrSubscriptionGone on 410, got %v", err)
	}
}
