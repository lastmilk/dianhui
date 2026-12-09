package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	dypns "github.com/alibabacloud-go/dypnsapi-20170525/v3/client"
	"github.com/alibabacloud-go/tea/dara"
)

type GeeTestResult struct {
	LotNumber     string `json:"lot_number"`
	CaptchaOutput string `json:"captcha_output"`
	PassToken     string `json:"pass_token"`
	GenTime       string `json:"gen_time"`
}

// GeeTest may add response metadata across widget releases. Keep strict JSON
// decoding for the surrounding API request, but accept only the four signed
// validation values from this provider object and ignore its extra metadata.
func (g *GeeTestResult) UnmarshalJSON(data []byte) error {
	type proof GeeTestResult
	var decoded proof
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*g = GeeTestResult(decoded)
	return nil
}

type GeeTestRuntimeSettings struct {
	Enabled    bool
	CaptchaID  string
	CaptchaKey string
}

type AliyunSMSRuntimeSettings struct {
	Enabled                                                             bool
	AccessKeyID, AccessKeySecret                                        string
	SignName, TemplateCode, TemplateParam, SchemeName, Region, Endpoint string
}

func (s AliyunSMSRuntimeSettings) Ready() bool {
	return s.AccessKeyID != "" && s.AccessKeySecret != "" && s.SignName != "" && s.TemplateCode != ""
}

type SecurityRuntimeSettings struct {
	GeeTest GeeTestRuntimeSettings
	SMS     AliyunSMSRuntimeSettings
}

func geeTestConfig() (captchaID, captchaKey string, configured bool) {
	captchaID = strings.TrimSpace(env("GEETEST_CAPTCHA_ID", ""))
	captchaKey = strings.TrimSpace(env("GEETEST_CAPTCHA_KEY", ""))
	return captchaID, captchaKey, captchaID != "" || captchaKey != ""
}

func (a *App) securityIntegrationSettings(ctx context.Context) (SecurityRuntimeSettings, error) {
	var stored SecurityIntegrationsConfig
	if err := a.view(ctx, func(s *State) error {
		stored = s.SecurityIntegrations
		return nil
	}); err != nil {
		return SecurityRuntimeSettings{}, err
	}
	var settings SecurityRuntimeSettings
	if stored.GeeTest.Configured {
		key, err := a.openSecret(stored.GeeTest.CaptchaKeyEncrypted)
		if err != nil {
			return SecurityRuntimeSettings{}, err
		}
		if key == "" {
			_, key, _ = geeTestConfig()
		}
		settings.GeeTest = GeeTestRuntimeSettings{Enabled: stored.GeeTest.Enabled, CaptchaID: strings.TrimSpace(stored.GeeTest.CaptchaID), CaptchaKey: key}
	} else {
		id, key, configured := geeTestConfig()
		settings.GeeTest = GeeTestRuntimeSettings{Enabled: configured, CaptchaID: id, CaptchaKey: key}
	}
	if stored.AliyunSMS.Configured {
		id, err := a.openSecret(stored.AliyunSMS.AccessKeyIDEncrypted)
		if err != nil {
			return SecurityRuntimeSettings{}, err
		}
		secret, err := a.openSecret(stored.AliyunSMS.AccessKeySecretEncrypted)
		if err != nil {
			return SecurityRuntimeSettings{}, err
		}
		envID, envSecret, envSign, envTemplate, envScheme, _, _ := smsSettings()
		if id == "" {
			id = envID
		}
		if secret == "" {
			secret = envSecret
		}
		signName, templateCode := strings.TrimSpace(stored.AliyunSMS.SignName), strings.TrimSpace(stored.AliyunSMS.TemplateCode)
		scheme := strings.TrimSpace(stored.AliyunSMS.SchemeName)
		if signName == "" {
			signName = envSign
		}
		if templateCode == "" {
			templateCode = envTemplate
		}
		if scheme == "" {
			scheme = envScheme
		}
		settings.SMS = AliyunSMSRuntimeSettings{
			Enabled: stored.AliyunSMS.Enabled, AccessKeyID: id, AccessKeySecret: secret,
			SignName: signName, TemplateCode: templateCode,
			TemplateParam: strings.TrimSpace(stored.AliyunSMS.TemplateParam), SchemeName: scheme,
			Region: strings.TrimSpace(stored.AliyunSMS.Region), Endpoint: strings.TrimSpace(stored.AliyunSMS.Endpoint),
		}
	} else {
		id, secret, sign, template, scheme, configured, _ := smsSettings()
		settings.SMS = AliyunSMSRuntimeSettings{
			Enabled: configured, AccessKeyID: id, AccessKeySecret: secret, SignName: sign, TemplateCode: template,
			TemplateParam: env("ALIYUN_DYPNS_TEMPLATE_PARAM", `{"code":"##code##"}`), SchemeName: scheme,
			Region: env("ALIYUN_DYPNS_REGION", "cn-hangzhou"), Endpoint: env("ALIYUN_DYPNS_ENDPOINT", "dypnsapi.aliyuncs.com"),
		}
	}
	if settings.SMS.Region == "" {
		settings.SMS.Region = "cn-hangzhou"
	}
	if settings.SMS.Endpoint == "" {
		settings.SMS.Endpoint = "dypnsapi.aliyuncs.com"
	}
	if settings.SMS.TemplateParam == "" {
		settings.SMS.TemplateParam = `{"code":"##code##"}`
	}
	return settings, nil
}

func verifyGeeTest(ctx context.Context, proof GeeTestResult, settings GeeTestRuntimeSettings) error {
	if !settings.Enabled {
		return nil
	}
	if settings.CaptchaID == "" || settings.CaptchaKey == "" {
		return bad(503, "极验配置不完整，请联系管理员")
	}
	if proof.LotNumber == "" || proof.CaptchaOutput == "" || proof.PassToken == "" || proof.GenTime == "" {
		return bad(400, "请先完成极验验证")
	}
	sign := hmac.New(sha256.New, []byte(settings.CaptchaKey))
	_, _ = sign.Write([]byte(proof.LotNumber))
	form := map[string]string{
		"lot_number": proof.LotNumber, "captcha_output": proof.CaptchaOutput,
		"pass_token": proof.PassToken, "gen_time": proof.GenTime,
		"sign_token": hex.EncodeToString(sign.Sum(nil)),
	}
	endpoint := "https://gcaptcha4.geetest.com/validate?captcha_id=" + url.QueryEscape(settings.CaptchaID)
	values := url.Values{}
	for name, value := range form {
		values.Set(name, value)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return bad(502, "极验服务暂时不可用")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return bad(502, "极验验证失败，请稍后重试")
	}
	defer response.Body.Close()
	var result struct {
		Result string `json:"result"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&result) != nil || result.Result != "success" {
		return bad(403, "极验验证未通过，请重试")
	}
	return nil
}

var phonePattern = regexp.MustCompile(`^1[3-9][0-9]{9}$`)

func smsSettings() (accessKeyID, accessKeySecret, signName, templateCode, scheme string, configured, ready bool) {
	accessKeyID = strings.TrimSpace(env("ALIYUN_ACCESS_KEY_ID", ""))
	accessKeySecret = strings.TrimSpace(env("ALIYUN_ACCESS_KEY_SECRET", ""))
	signName = strings.TrimSpace(env("ALIYUN_DYPNS_SIGN_NAME", ""))
	templateCode = strings.TrimSpace(env("ALIYUN_DYPNS_TEMPLATE_CODE", ""))
	scheme = strings.TrimSpace(env("ALIYUN_DYPNS_SCHEME_NAME", ""))
	configured = accessKeyID != "" || accessKeySecret != "" || signName != "" || templateCode != "" || scheme != ""
	ready = accessKeyID != "" && accessKeySecret != "" && signName != "" && templateCode != ""
	return accessKeyID, accessKeySecret, signName, templateCode, scheme, configured, ready
}

func aliyunDypns(settings AliyunSMSRuntimeSettings) (*dypns.Client, error) {
	if !settings.Ready() {
		return nil, fmt.Errorf("aliyun DYPNS is not configured")
	}
	config := &openapi.Config{AccessKeyId: dara.String(settings.AccessKeyID), AccessKeySecret: dara.String(settings.AccessKeySecret)}
	config.Endpoint = dara.String(settings.Endpoint)
	config.RegionId = dara.String(settings.Region)
	return dypns.NewClient(config)
}

func sendAliyunSMS(phone string, settings AliyunSMSRuntimeSettings) error {
	if !settings.Enabled {
		return bad(503, "短信服务暂未配置")
	}
	if !settings.Ready() {
		return bad(503, "短信服务配置不完整，请联系管理员")
	}
	client, err := aliyunDypns(settings)
	if err != nil {
		return bad(503, "短信服务暂时不可用")
	}
	request := &dypns.SendSmsVerifyCodeRequest{
		PhoneNumber: dara.String(phone), CountryCode: dara.String("86"),
		SignName: dara.String(settings.SignName), TemplateCode: dara.String(settings.TemplateCode),
		TemplateParam: dara.String(settings.TemplateParam),
		CodeLength:    dara.Int64(6), CodeType: dara.Int64(1), ValidTime: dara.Int64(300),
		Interval: dara.Int64(60), DuplicatePolicy: dara.Int64(1), ReturnVerifyCode: dara.Bool(false),
	}
	if settings.SchemeName != "" {
		request.SchemeName = dara.String(settings.SchemeName)
	}
	response, err := client.SendSmsVerifyCode(request)
	if err != nil || response == nil || response.GetBody() == nil || !dara.BoolValue(response.GetBody().GetSuccess()) || dara.StringValue(response.GetBody().GetCode()) != "OK" {
		return bad(502, "短信发送失败，请稍后重试")
	}
	return nil
}

func verifyAliyunSMS(phone, code string, settings AliyunSMSRuntimeSettings) error {
	if !settings.Enabled {
		return nil
	}
	if !settings.Ready() {
		return bad(503, "短信服务配置不完整，请联系管理员")
	}
	if !phonePattern.MatchString(phone) || len(code) < 4 || len(code) > 8 {
		return bad(400, "手机号或短信验证码格式无效")
	}
	client, err := aliyunDypns(settings)
	if err != nil {
		return bad(503, "短信服务暂时不可用")
	}
	request := &dypns.CheckSmsVerifyCodeRequest{
		PhoneNumber: dara.String(phone), CountryCode: dara.String("86"), VerifyCode: dara.String(code),
	}
	if settings.SchemeName != "" {
		request.SchemeName = dara.String(settings.SchemeName)
	}
	response, err := client.CheckSmsVerifyCode(request)
	if err != nil || response == nil || response.GetBody() == nil ||
		dara.StringValue(response.GetBody().GetCode()) != "OK" || response.GetBody().GetModel() == nil ||
		dara.StringValue(response.GetBody().GetModel().GetVerifyResult()) != "PASS" {
		return bad(403, "短信验证码错误或已过期")
	}
	return nil
}

func (a *App) sendRegistrationSMS(phone string, settings AliyunSMSRuntimeSettings) error {
	if !settings.Enabled {
		return bad(503, "短信服务暂未配置")
	}
	if !settings.Ready() {
		return bad(503, "短信服务配置不完整，请联系管理员")
	}
	now := time.Now()
	a.SMSAttemptMu.Lock()
	if a.SMSAttempts == nil {
		a.SMSAttempts = map[string]time.Time{}
	}
	for number, last := range a.SMSAttempts {
		if now.Sub(last) > 24*time.Hour {
			delete(a.SMSAttempts, number)
		}
	}
	if last, ok := a.SMSAttempts[phone]; ok && now.Sub(last) < time.Minute {
		a.SMSAttemptMu.Unlock()
		return bad(429, "该手机号每分钟只能获取一次验证码")
	}
	a.SMSAttempts[phone] = now
	a.SMSAttemptMu.Unlock()
	if err := sendAliyunSMS(phone, settings); err != nil {
		a.SMSAttemptMu.Lock()
		delete(a.SMSAttempts, phone)
		a.SMSAttemptMu.Unlock()
		return err
	}
	return nil
}
