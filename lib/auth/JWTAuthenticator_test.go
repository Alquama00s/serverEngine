package auth

import (
	"net/http"
	"testing"
	"time"

	authModel "github.com/Alquama00s/serverEngine/lib/auth/model"
	routingModel "github.com/Alquama00s/serverEngine/lib/routing/model"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
)

func reqWithAuth(t *testing.T, auth string) *routingModel.Request {
	t.Helper()
	r, _ := http.NewRequest(http.MethodGet, "/", nil)
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	return &routingModel.Request{RawRequest: r}
}

func principalOf(t *testing.T, req *routingModel.Request) *authModel.Principal {
	t.Helper()
	v := req.GetMetaData("auth.principal")
	if v == nil {
		t.Fatal("auth.principal not set")
	}
	return v.(*authModel.Principal)
}

func TestJWTFallsBackToGuest(t *testing.T) {
	j := NewJwtAuthenticator()
	valid, err := j.CreateToken([]string{"p"}, []string{"r"}, "id", "user")
	if err != nil {
		t.Fatal(err)
	}

	// expired token signed with a valid key
	expiredClaims := JWTClaims{Claims: jwt.Claims{
		Subject: "user",
		Expiry:  jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		ID:      uuid.NewString(),
	}}
	key := j.webKeys[0]
	signer, _ := jose.NewSigner(jose.SigningKey{Key: key, Algorithm: jose.SignatureAlgorithm(key.Algorithm)},
		(&jose.SignerOptions{}).WithHeader("kid", key.KeyID))
	expired, _ := jwt.Signed(signer).Claims(expiredClaims).Serialize()

	cases := map[string]string{
		"empty":        "",
		"empty bearer": "Bearer ",
		"malformed":    "Bearer not.a.jwt",
		"other scheme": "Basic abc",
		"expired":      "Bearer " + expired,
	}
	for name, h := range cases {
		req := reqWithAuth(t, h)
		if err := j.ParsePrincipal(req); err != nil {
			t.Errorf("%s: unexpected error %v", name, err)
		}
		if p := principalOf(t, req); p != authModel.GuestPrincipal() {
			t.Errorf("%s: expected guest principal", name)
		}
	}

	req := reqWithAuth(t, "Bearer "+valid)
	if err := j.ParsePrincipal(req); err != nil {
		t.Fatal(err)
	}
	if p := principalOf(t, req); p == authModel.GuestPrincipal() || p.GetUserName() != "user" {
		t.Errorf("valid token should authenticate as user")
	}
}
