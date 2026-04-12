package captcha

import (
	"github.com/mojocn/base64Captcha"
	"sync"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/redis"
)

type Captcha struct {
	Base64Captcha *base64Captcha.Captcha
}

var once sync.Once

var internalCaptcha *Captcha

func NewCaptcha() *Captcha {
	once.Do(func() {
		internalCaptcha = &Captcha{}

		store := RedisStore{
			RedisClient: redis.Redis,
			KeyPrefix:   config.GetString("app.name") + ":captcha:",
		}

		driver := base64Captcha.NewDriverDigit(
			config.GetInt("captcha.height"),
			config.GetInt("captcha.width"),
			config.GetInt("captcha.length"),
			config.GetFloat64("captcha.maxskew"),
			config.GetInt("captcha.dotcount"),
		)

		internalCaptcha.Base64Captcha = base64Captcha.NewCaptcha(driver, &store)
	})

	return internalCaptcha
}

func (c *Captcha) GenerateCaptcha() (id string, b64s string, answer string, err error) {
	return c.Base64Captcha.Generate()
}

func (c *Captcha) VerifyCaptcha(id string, answer string) (match bool) {

	if !app.IsProduction() && id == config.GetString("captcha.testing_key") {
		return true
	}

	return c.Base64Captcha.Verify(id, answer, config.GetBool("captcha.verify_clear"))
}
