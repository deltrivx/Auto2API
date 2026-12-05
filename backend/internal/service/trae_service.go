package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// traeModelsCacheExtraKey 是 Trae 上游模型目录在 accounts.extra 里的落库键。
//
// 与 WorkBuddy 的 workbuddy_models_cache 对齐：编辑页的模型列表（GET /models）
// 读这份缓存，「同步上游支持的模型」负责写。不落内置清单，避免呈现已下线模型。
const traeModelsCacheExtraKey = "trae_models_cache"

// TraeAccountModel 是账号可用模型列表的一项（供测试弹窗与白名单选择）。
type TraeAccountModel struct {
	ID              string `json:"id"`
	Object          string `json:"object"`
	Type            string `json:"type"`
	DisplayName     string `json:"display_name"`
	ContextWindow   int64  `json:"context_window,omitempty"`
	MaxOutputTokens int64  `json:"max_output_tokens,omitempty"`
}

// Trae 登录服务的对外接口（管理端直接调用）。
//
// 内部实现在 trae_oauth.go / trae_api.go，这里只做导出与错误收敛，
// 与 WorkBuddy 的服务层形状保持一致。

// TraeAuthInstruction 是生成授权链接的返回。
type TraeAuthInstruction = traeAuthInstruction

// TraeModel 是模型目录里的一条（导出别名）。
type TraeModel = traeModel

// TraeAuthResult 是一次完成的授权。
type TraeAuthResult struct {
	// Platform 回显站点。
	Platform string `json:"platform"`
	// Credentials 可直接提交给账号创建接口。
	Credentials map[string]any `json:"credentials"`
	// UID / Name 用于账号命名与展示。
	UID  string `json:"uid,omitempty"`
	Name string `json:"name,omitempty"`
	// Region 是国际站的部署区域（us / sg），国内站为空。
	Region string `json:"region,omitempty"`
	// AuthHost 是登录态声明的续期主机（企业账号可能不同于默认主机）。
	AuthHost string `json:"auth_host,omitempty"`
}

// TraeOAuthService 是 Trae 的登录与账号能力。
type TraeOAuthService struct{}

// NewTraeOAuthService 构造服务。
func NewTraeOAuthService() *TraeOAuthService { return &TraeOAuthService{} }

// StartAuth 生成授权链接，并在服务端暂存该账号的设备身份。
func (s *TraeOAuthService) StartAuth(platform string) (*TraeAuthInstruction, error) {
	return startTraeAuthorization(platform)
}

// CompleteAuth 用粘贴回来的回调地址完成授权。
//
// 设备由服务端按 state 取出，不经过浏览器；用户只需把地址栏内容原样贴回。
func (s *TraeOAuthService) CompleteAuth(ctx context.Context, state, callbackURL string) (*TraeAuthResult, error) {
	state = strings.TrimSpace(state)
	if state == "" {
		return nil, errors.New("trae: state 为空，请重新生成授权链接")
	}
	session, ok := traeAuthStore.take(state)
	if !ok {
		return nil, errors.New("trae: 授权会话已过期，请重新生成链接")
	}
	parsed, err := parseTraeCallback(callbackURL)
	if err != nil {
		return nil, err
	}
	creds := parsed.credentials(session.Platform, session.Device)

	// 回调里只给了 refreshToken 的情况（部分登录方式如此）：立刻用设备换一次票，
	// 否则落库的 access_token 为空，建号后第一次请求必然失败。
	if parsed.Token == "" && parsed.RefreshToken != "" {
		if site := traeSiteForPlatform(session.Platform); site != nil {
			seed := traeToken{
				Refresh:  parsed.RefreshToken,
				ClientID: parsed.ClientID,
				AuthHost: parsed.AuthHost,
				Region:   parsed.Region,
				Device:   session.Device,
			}
			if refreshed, err := traeExchangeToken(ctx, traeClient, site, seed); err == nil {
				creds["access_token"] = refreshed.Access
				if refreshed.Refresh != "" {
					creds["refresh_token"] = refreshed.Refresh
				}
				if !refreshed.ExpiresAt.IsZero() {
					creds["expires_at"] = refreshed.ExpiresAt.Format(time.RFC3339)
					creds["expiresAt"] = refreshed.ExpiresAt.UTC().Format(time.RFC3339)
				}
				if refreshed.UID != "" {
					creds["uid"] = refreshed.UID
				}
			}
		}
	}

	return &TraeAuthResult{
		Platform:    session.Platform,
		Credentials: creds,
		UID:         parsed.UID,
		Name:        parsed.Name,
		Region:      parsed.Region,
		AuthHost:    parsed.AuthHost,
	}, nil
}

// Models 拉取账号的模型目录。
func (s *TraeOAuthService) Models(ctx context.Context, account *Account) ([]TraeModel, error) {
	site, token, err := traeAccountContext(account)
	if err != nil {
		return nil, err
	}
	return fetchTraeModels(ctx, site, token)
}

// Credits 读取账号额度（原生单位，展示层再折算成积分）。
func (s *TraeOAuthService) Credits(ctx context.Context, account *Account) (*TraeCredits, error) {
	site, token, err := traeAccountContext(account)
	if err != nil {
		return nil, err
	}
	return fetchTraeCredits(ctx, site, token)
}

// Refresh 用 refresh token 续期，返回可直接写回账号的凭据。
func (s *TraeOAuthService) Refresh(ctx context.Context, account *Account) (map[string]any, error) {
	site, token, err := traeAccountContext(account)
	if err != nil {
		return nil, err
	}
	result, err := traeExchangeToken(ctx, traeClient, site, token)
	if err != nil {
		return nil, err
	}
	creds := map[string]any{}
	for key, value := range account.Credentials {
		creds[key] = value
	}
	creds["access_token"] = result.Access
	if result.Refresh != "" {
		creds["refresh_token"] = result.Refresh
	}
	if !result.ExpiresAt.IsZero() {
		creds["expires_at"] = result.ExpiresAt.Format("2006-01-02T15:04:05Z07:00")
		creds["expiresAt"] = result.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	if result.UID != "" {
		creds["uid"] = result.UID
	}
	if result.Region != "" {
		creds["region"] = result.Region
	}
	return creds, nil
}

// RotateDevice 为账号换一套设备身份（换完必须写回凭据，否则下次请求带不上）。
func (s *TraeOAuthService) RotateDevice(account *Account) (map[string]any, error) {
	site := traeSiteForPlatform(account.Platform)
	if site == nil {
		return nil, fmt.Errorf("trae: 不支持的平台 %q", account.Platform)
	}
	device, err := newTraeDevice(site)
	if err != nil {
		return nil, err
	}
	creds := map[string]any{}
	for key, value := range account.Credentials {
		creds[key] = value
	}
	creds["device_id"] = device.DeviceID
	creds["machine_id"] = device.MachineID
	creds["device_brand"] = device.DeviceBrand
	creds["device_type"] = device.DeviceType
	creds["os_version"] = device.OSVersion
	creds["device_private_key"] = device.PrivateKeyPEM
	creds["device_public_key"] = device.PublicKeyPEM
	return creds, nil
}

// DeviceInfo 返回账号当前设备与硬件画像（不含私钥）。
//
// 除了 Trae 真正会发出去的设备字段，这里还按同一套维度派生一份硬件画像，
// 让「指纹」弹窗与 WorkBuddy 完全同构（CPU / 内存 / GPU / 磁盘 / 屏幕）。
// 画像由 machine_id 确定性派生，不落库也不会变。
func (s *TraeOAuthService) DeviceInfo(account *Account) map[string]any {
	token := traeTokenOf(account.Credentials)
	if token.Device == nil {
		return nil
	}
	profile := traeHardwareProfile(account, token.Device)
	out := map[string]any{
		"device_id":    token.Device.DeviceID,
		"machine_id":   token.Device.MachineID,
		"device_brand": token.Device.DeviceBrand,
		"device_type":  token.Device.DeviceType,
		"os_version":   token.Device.OSVersion,
		// 与 WorkBuddy 指纹同名的展示字段。
		"os":             "Windows",
		"arch":           "x64",
		"cpu_model":      profile.CPUModel,
		"cpu_cores":      profile.CPUCores,
		"memory_size":    profile.MemorySize,
		"gpu":            profile.GPU,
		"disk":           profile.Disk,
		"screen":         profile.Screen,
		"session_id":     token.Device.MachineID,
		"mac":            traeDerivedMAC(token.Device.MachineID),
		"hostname":       profile.Hostname,
		"timezone":       profile.Timezone,
		"locale":         profile.Locale,
		"fonts":          profile.Fonts,
		"webgl_vendor":   profile.WebGLVendor,
		"webgl_renderer": profile.WebGLRenderer,
		"ua":             profile.UA,
		"persisted":      true,
	}
	return out
}

// traeHardwareProfile 从设备机器码派生一份 Windows 硬件画像。
//
// Trae 的客户端形态是 Windows 桌面端，所以固定取 Windows 家族：派生结果若是
// Mac 就换一个盐继续，直到命中 Windows 为止（确定性，不依赖随机数）。
func traeHardwareProfile(account *Account, device *traeDevice) workBuddyFingerprintProfile {
	seed := ""
	if device != nil {
		seed = device.MachineID
	}
	if seed == "" && account != nil {
		seed = traeStringValue(account.Credentials, "machine_id")
	}
	if seed == "" {
		seed = "trae"
	}
	for salt := 0; salt < 32; salt++ {
		profile := workBuddyDeriveProfile("trae:"+seed, salt)
		if profile.OS == "Win32" {
			return profile
		}
	}
	return workBuddyDeriveProfile("trae:"+seed, 0)
}

// traeDerivedMAC 从机器码派生一个稳定的 MAC 地址（展示用）。
func traeDerivedMAC(machineID string) string {
	sum := workBuddySHA256([]byte("trae-mac:" + machineID))
	hexChars := "0123456789ABCDEF"
	out := make([]byte, 17)
	for i := 0; i < 6; i++ {
		b := sum[i]
		if i == 0 {
			b = (b | 0x02) & 0xFE // 本地管理地址、单播
		}
		out[i*3] = hexChars[b>>4]
		out[i*3+1] = hexChars[b&0x0F]
		if i < 5 {
			out[i*3+2] = ':'
		}
	}
	return string(out)
}

// traeAccountContext 取出账号的站点与登录态。
func traeAccountContext(account *Account) (*traeSite, traeToken, error) {
	if account == nil {
		return nil, traeToken{}, errors.New("trae: 账号为空")
	}
	site := traeSiteForPlatform(account.Platform)
	if site == nil {
		return nil, traeToken{}, fmt.Errorf("trae: 不支持的平台 %q", account.Platform)
	}
	token := traeTokenOf(account.Credentials)
	if token.Access == "" && token.Refresh == "" {
		return nil, traeToken{}, errors.New("trae: 账号缺少登录态，请重新授权")
	}
	return site, token, nil
}

// traeDefaultModelMapping 在创建账号时拉一次模型目录，作为默认的 model_mapping。
//
// 目录完全来自上游（/api/ide/v1/batch_get_detail_param，回落逐 function），
// 不做任何内置清单：拉不到就留空，由用户在账号页手动同步，而不是塞一份会过期的表。
func (s *adminServiceImpl) traeDefaultModelMapping(ctx context.Context, input *CreateAccountInput) map[string]string {
	site := traeSiteForPlatform(input.Platform)
	if site == nil || len(input.Credentials) == 0 {
		return nil
	}
	token := traeTokenOf(input.Credentials)
	if token.Access == "" {
		return nil
	}
	models, err := fetchTraeModels(ctx, site, token)
	if err != nil || len(models) == 0 {
		return nil
	}
	out := make(map[string]string, len(models))
	for _, m := range models {
		out[m.ID] = m.ID
	}
	return out
}

// traeModelFunctions 返回 模型名 → 所属 function，随模型目录一起落库。
//
// 模型只在某一 function 下存在时，用别的 function 发它会得到
// 「param is invalid」。记下来才能直接走对的入口。
func (s *adminServiceImpl) traeModelFunctions(ctx context.Context, input *CreateAccountInput) map[string]string {
	site := traeSiteForPlatform(input.Platform)
	if site == nil || len(input.Credentials) == 0 {
		return nil
	}
	token := traeTokenOf(input.Credentials)
	if token.Access == "" {
		return nil
	}
	models, err := fetchTraeModels(ctx, site, token)
	if err != nil || len(models) == 0 {
		return nil
	}
	out := make(map[string]string, len(models))
	for _, m := range models {
		if m.Function != "" {
			out[m.ID] = m.Function
		}
	}
	return out
}

// traeDevModelNames 返回 模型名 → __dev 型号 的映射，随 model_mapping 一起落库。
//
// 发对话时必须带 __dev 型号（payload 的 model_name），否则上游返回
// 「failed to get app config: record not found」。
func (s *adminServiceImpl) traeDevModelNames(ctx context.Context, input *CreateAccountInput) map[string]string {
	site := traeSiteForPlatform(input.Platform)
	if site == nil || len(input.Credentials) == 0 {
		return nil
	}
	token := traeTokenOf(input.Credentials)
	if token.Access == "" {
		return nil
	}
	models, err := fetchTraeModels(ctx, site, token)
	if err != nil || len(models) == 0 {
		return nil
	}
	out := make(map[string]string, len(models))
	for _, m := range models {
		if m.DevModel != "" {
			out[m.ID] = m.DevModel
		}
	}
	return out
}

// refreshTraeDerivedModelCredentials 依据 model_mapping 刷新派生凭据。
//
// 账号编辑页只提交 model_mapping（白名单/映射），但转发链路还要用
// model_dev_names（payload 的 __dev 型号）与 model_functions（模型所属
// function）。不同步刷新的话，新增模型会走 "模型名+__dev" 兜底并缺 function，
// 上游回 param is invalid。拉取上游失败时保留原值，不阻断保存。
func (s *adminServiceImpl) refreshTraeDerivedModelCredentials(ctx context.Context, account *Account) {
	if account == nil || len(account.Credentials) == 0 {
		return
	}
	rawMapping, ok := account.Credentials["model_mapping"].(map[string]any)
	if !ok || len(rawMapping) == 0 {
		return
	}
	wanted := make(map[string]struct{}, len(rawMapping))
	for _, v := range rawMapping {
		if name, ok := v.(string); ok && name != "" {
			wanted[name] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return
	}
	site := traeSiteForPlatform(account.Platform)
	if site == nil {
		return
	}
	token := traeTokenOf(account.Credentials)
	if token.Access == "" {
		return
	}
	models, err := fetchTraeModels(ctx, site, token)
	if err != nil || len(models) == 0 {
		return
	}
	devNames := make(map[string]any, len(wanted))
	functions := make(map[string]any, len(wanted))
	for _, m := range models {
		if _, ok := wanted[m.ID]; !ok {
			continue
		}
		if m.DevModel != "" {
			devNames[m.ID] = m.DevModel
		}
		if m.Function != "" {
			functions[m.ID] = m.Function
		}
	}
	if len(devNames) > 0 {
		account.Credentials["model_dev_names"] = devNames
	}
	if len(functions) > 0 {
		account.Credentials["model_functions"] = functions
	}
}

// SyncTraeUpstreamModels 实时拉取 Trae 上游模型目录，供账号编辑页
// 「同步上游支持的模型」使用。
//
// 与 WorkBuddy 的同步一致：不复用任何内置清单，直接读上游当前下发的模型，
// 避免把已下线的模型并入白名单。返回的 metadata 带上游给的上下文与
// 最大输出，供前端展示与后续模型能力判断使用。
func (s *AccountTestService) SyncTraeUpstreamModels(ctx context.Context, account *Account) (*UpstreamModelCatalog, error) {
	site, token, err := traeAccountContext(account)
	if err != nil {
		return nil, err
	}
	models, err := fetchTraeModels(ctx, site, token)
	if err != nil {
		return nil, err
	}
	catalog := &UpstreamModelCatalog{
		Models:          make([]string, 0, len(models)),
		Metadata:        make(map[string]UpstreamModelMetadata, len(models)),
		DiscoverySource: "trae_upstream",
	}
	for _, m := range models {
		catalog.Models = append(catalog.Models, m.ID)
		meta := UpstreamModelMetadata{ID: m.ID, DisplayName: m.Name}
		if m.Context > 0 {
			meta.ContextWindow = int64(m.Context)
			meta.MaxContextWindow = int64(m.Context)
		}
		if m.MaxOutput > 0 {
			meta.MaxOutputTokens = int64(m.MaxOutput)
		}
		catalog.Metadata[m.ID] = meta
	}
	if s.accountRepo != nil && account != nil && account.ID > 0 {
		if persistErr := s.persistTraeModels(ctx, account, models); persistErr != nil {
			slog.Warn("trae_models_cache_persist_failed",
				"account_id", account.ID, "error", persistErr)
		}
	}
	return catalog, nil
}

// persistTraeModels 把实时拉到的模型目录写入 accounts.extra 并更新内存副本。
//
// 只缓存目录，不改 credentials.model_mapping——那是用户的选择，
// 由用户在编辑页确认后保存；保存链路会按最新目录刷新 model_dev_names /
// model_functions 这两个派生字段。
func (s *AccountTestService) persistTraeModels(ctx context.Context, account *Account, models []traeModel) error {
	payload := TraeModelsCacheExtra(models, time.Now())
	if err := s.accountRepo.UpdateExtra(ctx, account.ID, map[string]any{traeModelsCacheExtraKey: payload}); err != nil {
		return err
	}
	extra := make(map[string]any, len(account.Extra)+1)
	for k, v := range account.Extra {
		extra[k] = v
	}
	extra[traeModelsCacheExtraKey] = payload
	account.Extra = extra
	return nil
}

// TraeModelsCacheExtra 构造 trae_models_cache 的落库结构。
func TraeModelsCacheExtra(models []traeModel, fetchedAt time.Time) map[string]any {
	list := make([]any, 0, len(models))
	for _, m := range models {
		item := map[string]any{
			"id":           m.ID,
			"display_name": m.Name,
		}
		if m.Context > 0 {
			item["context_window"] = m.Context
		}
		if m.MaxOutput > 0 {
			item["max_output_tokens"] = m.MaxOutput
		}
		list = append(list, item)
	}
	return map[string]any{
		"models":     list,
		"updated_at": fetchedAt.UTC().Format(time.RFC3339),
		"source":     "trae_upstream",
	}
}

// TraeCachedModels 从账号 extra 读取上游目录缓存（权威数据源）。
func TraeCachedModels(account *Account) []TraeAccountModel {
	if account == nil || account.Extra == nil {
		return nil
	}
	payload, ok := account.Extra[traeModelsCacheExtraKey].(map[string]any)
	if !ok {
		return nil
	}
	rawList, ok := payload["models"].([]any)
	if !ok || len(rawList) == 0 {
		return nil
	}
	out := make([]TraeAccountModel, 0, len(rawList))
	for _, raw := range rawList {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id := traeCacheString(item["id"])
		if id == "" {
			continue
		}
		name := traeCacheString(item["display_name"])
		if name == "" {
			name = id
		}
		out = append(out, TraeAccountModel{
			ID:              id,
			Object:          "model",
			Type:            "model",
			DisplayName:     name,
			ContextWindow:   traeCacheInt64(item["context_window"]),
			MaxOutputTokens: traeCacheInt64(item["max_output_tokens"]),
		})
	}
	return out
}

func traeCacheString(v any) string {
	s, _ := v.(string)
	return s
}

// traeCacheInt64 兼容 JSONB 反序列化后的 float64 与手写的 int。
func traeCacheInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}

// TraeAccountModels 返回账号当前可用的模型（编辑页列表与测试弹窗）。
//
// 优先读 trae_models_cache；缓存为空（新导入或从未同步过）时返回空列表，
// 由调用方触发一次实时同步并写回缓存。不再每次请求都实时打上游：
// 这样「同步最新支持的模型」= 重置为缓存快照，「同步上游支持的模型」= 实时
// 拉取并刷新缓存，两者数据源分离，与 WorkBuddy 的行为一致。
func TraeAccountModels(ctx context.Context, account *Account) []TraeAccountModel {
	_ = ctx
	cached := TraeCachedModels(account)
	// 缓存是**上游支持的全部模型**；这里要的是**当前实际能用**的模型。
	// 上游目录不带可用性标记（实测 is_invisible_to_user 与能否调用不对应：
	// glm-5.4 在目录里可见却一律 502），只能按探测结果过滤。
	// 未探测过的新模型仍保留，避免上线后要等一轮探测才出现在广场上。
	avail := TraeModelAvailabilityOf(account)
	if len(avail) == 0 {
		return cached
	}
	out := make([]TraeAccountModel, 0, len(cached))
	for _, m := range cached {
		if v, probed := avail[lowerASCII(m.ID)]; !probed || v {
			out = append(out, m)
		}
	}
	return out
}

// TraeCreditsSnapshot 读取账号额度（原生单位），供积分明细接口使用。
func TraeCreditsSnapshot(ctx context.Context, account *Account) (*TraeCredits, error) {
	site, token, err := traeAccountContext(account)
	if err != nil {
		return nil, err
	}
	return fetchTraeCredits(ctx, site, token)
}

