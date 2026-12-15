package jwt

import (
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/gin-gonic/gin"
	jwtpkg "github.com/golang-jwt/jwt/v5"
)

var (
	ErrTokenExpired           error = errors.New("令牌已过期")
	ErrTokenExpiredMaxRefresh error = errors.New("令牌已过最大刷新时间")
	ErrTokenMalformed         error = errors.New("请求令牌格式有误")
	ErrTokenInvalid           error = errors.New("请求令牌无效")
	ErrHeaderEmpty            error = errors.New("需要认证才能访问！")
	ErrHeaderMalformed        error = errors.New("authorization token 格式有误")
)

type JWT struct {
	SignKey    []byte
	MaxRefresh time.Duration
}

type JWTCustomClaims struct {
	UserID         string `json:"user_id"`
	UserName       string `json:"user_name"`
	SessionVersion int64  `json:"session_version"`
	ExpireAtTime   int64  `json:"expire_time"`

	// JWT 规定了7个官方字段，提供使用:
	// - iss (issuer)：发布者
	// - sub (subject)：主题
	// - iat (Issued At)：生成签名的时间
	// - exp (expiration time)：签名过期时间
	// - aud (audience)：观众，相当于接受者
	// - nbf (Not Before)：生效时间
	// - jti (JWT ID)：编号
	jwtpkg.RegisteredClaims
}

func NewJWT() *JWT {
	return &JWT{
		SignKey:    []byte(config.GetString("app.key")),
		MaxRefresh: time.Duration(config.GetInt64("jwt.max_refresh_time")) * time.Minute,
	}
}

func (jwt *JWT) ParserToken(c *gin.Context) (*JWTCustomClaims, error) {

	tokenString, parseErr := jwt.getTokenFromHeader(c)
	if parseErr != nil {
		return nil, parseErr
	}

	token, err := jwt.parseTokenString(tokenString)

	if err != nil || token == nil || !token.Valid {
		if errors.Is(err, jwtpkg.ErrTokenMalformed) {
			return nil, ErrTokenMalformed
		} else if errors.Is(err, jwtpkg.ErrTokenSignatureInvalid) {
			return nil, ErrTokenInvalid
		} else if errors.Is(err, jwtpkg.ErrTokenExpired) || errors.Is(err, jwtpkg.ErrTokenNotValidYet) {
			return nil, ErrTokenExpired
		} else {
			return nil, ErrTokenInvalid
		}
	}

	if claims, ok := token.Claims.(*JWTCustomClaims); ok && claims.UserID != "" && claims.IssuedAt != nil {
		return claims, nil
	}

	return nil, ErrTokenInvalid
}

func (jwt *JWT) RefreshToken(c *gin.Context) (string, error) {

	claims, err := jwt.ParserToken(c)
	if err != nil {
		return "", err
	}

	x := app.TimeNow().Add(-jwt.MaxRefresh).Unix()
	if claims.IssuedAt.Unix() > x {
		claims.RegisteredClaims.ExpiresAt = jwt.expireAtTime()
		claims.ExpireAtTime = claims.ExpiresAt.Unix()
		return jwt.createToken(*claims)
	}

	return "", ErrTokenExpiredMaxRefresh
}

func (jwt *JWT) IssueToken(userID string, userName string, sessionVersion int64) string {
	expireAtTime := jwt.expireAtTime()
	claims := JWTCustomClaims{
		UserID:         userID,
		UserName:       userName,
		SessionVersion: sessionVersion,
		ExpireAtTime:   expireAtTime.Unix(),
		RegisteredClaims: jwtpkg.RegisteredClaims{
			ID:        rand.Text(),
			NotBefore: jwtpkg.NewNumericDate(app.TimeNow()),
			IssuedAt:  jwtpkg.NewNumericDate(app.TimeNow()),
			ExpiresAt: expireAtTime,
			Issuer:    config.GetString("app.name"),
		},
	}

	token, err := jwt.createToken(claims)
	if err != nil {
		logger.LogIf(err)
		return ""
	}

	return token
}

func (jwt *JWT) createToken(claims JWTCustomClaims) (string, error) {
	// 使用HS256算法进行token生成
	token := jwtpkg.NewWithClaims(jwtpkg.SigningMethodHS256, claims)
	return token.SignedString(jwt.SignKey)
}

func (jwt *JWT) expireAtTime() *jwtpkg.NumericDate {
	timeNow := app.TimeNow()

	var expireTime int64
	if config.GetBool("app.debug") {
		expireTime = config.GetInt64("jwt.debug_expire_time")
	} else {
		expireTime = config.GetInt64("jwt.expire_time")
	}

	expire := time.Duration(expireTime) * time.Minute
	return jwtpkg.NewNumericDate(timeNow.Add(expire))
}

func (jwt *JWT) parseTokenString(tokenString string) (*jwtpkg.Token, error) {
	return jwtpkg.ParseWithClaims(tokenString, &JWTCustomClaims{}, func(token *jwtpkg.Token) (interface{}, error) {
		return jwt.SignKey, nil
	}, jwtpkg.WithValidMethods([]string{jwtpkg.SigningMethodHS256.Alg()}), jwtpkg.WithExpirationRequired())
}

func (jwt *JWT) getTokenFromHeader(c *gin.Context) (string, error) {
	authHeader := c.Request.Header.Get("Authorization")
	if authHeader == "" {
		return "", ErrHeaderEmpty
	}
	parts := strings.SplitN(authHeader, " ", 2)
	if !(len(parts) == 2 && parts[0] == "Bearer") {
		return "", ErrHeaderMalformed
	}
	return parts[1], nil
}
