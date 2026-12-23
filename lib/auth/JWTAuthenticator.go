package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	authModel "github.com/Alquama00s/serverEngine/lib/auth/model"
	routingModel "github.com/Alquama00s/serverEngine/lib/routing/model"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
)

type JWTAuthenticator struct {
	webKeys             []*jose.JSONWebKey
	signatureAlgorithms []jose.SignatureAlgorithm
	tokenExpiryDuration time.Duration
}

type JWTClaims struct {
	Roles     []string
	Privilege []string
	UserId    string
	jwt.Claims
}

var (
	newJWTAuthenticator *JWTAuthenticator
	jwtOnce             sync.Once
)

const (
	INVALID_CREDS = "invalid credentials or credential expired"
)

func NewJwtAuthenticator() *JWTAuthenticator {
	jwtOnce.Do(func() {
		sigAlgo := []jose.SignatureAlgorithm{jose.RS256, jose.RS384}
		keys := make([]*jose.JSONWebKey, len(sigAlgo))

		for i := range sigAlgo {
			rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				panic(err)
			}
			keys[i] = &jose.JSONWebKey{
				Key:       rsaKey,
				KeyID:     uuid.NewString() + strconv.Itoa(i),
				Algorithm: string(sigAlgo[i]),
				Use:       "sig",
			}
		}

		newJWTAuthenticator = &JWTAuthenticator{
			webKeys:             keys,
			signatureAlgorithms: sigAlgo,
			tokenExpiryDuration: time.Hour * 24,
		}
	})
	return newJWTAuthenticator
}

// ParsePrincipal resolves the principal from a Bearer token. Any token that is
// missing, malformed, badly signed or expired resolves to the guest principal
// instead of failing the request.
func (j *JWTAuthenticator) ParsePrincipal(req *routingModel.Request) error {
	if req == nil || req.RawRequest == nil {
		return routingModel.NewErrorMessage(INVALID_CREDS)
	}

	authHeader := req.RawRequest.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Bearer ") {
		req.SetMetaData("auth.principal", authModel.GuestPrincipal())
		return nil
	}

	rawToken := authHeader[len("Bearer "):]
	claim, ok := j.verify(rawToken)
	if !ok {
		req.SetMetaData("auth.principal", authModel.GuestPrincipal())
		return nil
	}

	priv := make(map[string]struct{})
	role := make(map[string]struct{})

	for _, r := range claim.Roles {
		role[r] = struct{}{}
	}
	for _, p := range claim.Privilege {
		priv[p] = struct{}{}
	}

	req.SetMetaData("auth.principal", authModel.NewAuthenticatedPrincipal(claim.Subject, rawToken,
		"Bearer", claim.UserId, priv, role, *claim))

	return nil
}

// verify checks the signature, key id, and time-based claims (exp, nbf, iat).
// It returns false for any token that should be treated as unauthenticated.
func (j *JWTAuthenticator) verify(rawToken string) (*JWTClaims, bool) {
	parsedJwt, err := jwt.ParseSigned(rawToken, j.signatureAlgorithms)
	if err != nil || len(parsedJwt.Headers) == 0 {
		return nil, false
	}

	// KeyID is "<uuid (36 chars)><key index digit>", see NewJwtAuthenticator.
	keyID := parsedJwt.Headers[0].KeyID
	if len(keyID) < 37 {
		return nil, false
	}
	kIndex, err := strconv.Atoi(keyID[36:37])
	if err != nil || kIndex < 0 || kIndex >= len(j.webKeys) {
		return nil, false
	}
	rsaKey, ok := j.webKeys[kIndex].Key.(*rsa.PrivateKey)
	if !ok {
		return nil, false
	}

	var claim JWTClaims
	if err := parsedJwt.Claims(&rsaKey.PublicKey, &claim); err != nil {
		return nil, false
	}
	if err := claim.Claims.ValidateWithLeeway(jwt.Expected{Time: time.Now()}, 0); err != nil {
		return nil, false
	}
	return &claim, true
}

func (j *JWTAuthenticator) CreateToken(priv, role []string, userId string, userName string) (string, error) {
	// role := make([]string, len(user.Roles))
	// var priv []string
	// for i, r := range user.Roles {
	// 	role[i] = r.Name
	// 	for _, p := range r.Privileges {
	// 		priv = append(priv, p.Name)
	// 	}
	// }

	claims := JWTClaims{
		Roles:     role,
		Privilege: priv,
		UserId:    userId,
		Claims: jwt.Claims{
			Issuer:    "assist",
			Audience:  []string{userName},
			Subject:   userName,
			Expiry:    jwt.NewNumericDate(time.Now().Add(j.tokenExpiryDuration)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
			ID:        uuid.NewString(),
		},
	}
	i, err := rand.Int(rand.Reader, big.NewInt(int64(len(j.webKeys))))
	if err != nil {
		return "", err
	}
	key := j.webKeys[i.Int64()]

	signer, err := jose.NewSigner(jose.SigningKey{Key: key, Algorithm: jose.SignatureAlgorithm(key.Algorithm)}, nil)
	if err != nil {
		return "", err
	}

	token, err := jwt.Signed(signer).Claims(claims).Serialize()

	return token, err
}

func (a *JWTAuthenticator) Apply() {
	ApplyAuthenticator(a)
}
