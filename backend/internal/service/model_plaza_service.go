package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// PlazaOfficialPricing 模型广场展示用的官方参考价（USD per token），与计费同源：
// LiteLLM → 内置兜底价卡 → 模型策略。字段为 nil 表示该项缺失（0 视为未配置）。
type PlazaOfficialPricing struct {
	InputPrice         *float64
	OutputPrice        *float64
	CacheWritePrice    *float64 // 5m 缓存写入（= LiteLLM cache_creation）
	CacheWrite1hPrice  *float64 // 1h 缓存写入，仅计费会区分 5m/1h 时给出
	CacheWrite12hPrice *float64 // OpenAI 12h cache-write price
	CacheReadPrice     *float64
	// Intervals 官方长上下文阶梯（多档时给出），不受分组开关影响。
	Intervals []PricingInterval
}

// PlazaModel 模型广场中单个模型条目：按实收口径合成的展示定价 + 官方参考价。
type PlazaModel struct {
	Name            string
	Platform        string
	Pricing         *ChannelModelPricing
	OfficialPricing *PlazaOfficialPricing
	// LongContextBasis 多档时的计价基准（整单 / 仅超出部分），单档为空。
	LongContextBasis ContextPricingBasis
	// TimePricing 计费会生效的分时倍率时段；无分时为 nil。
	TimePricing *TimePricingSchedule
}

// PlazaGroup 模型广场中以分组为顶层的条目。
//
// 与 AvailableGroupRef 相比多了 Description 与 Models；Models 来自该分组关联渠道的
// 支持模型（普通分组按分组平台隔离，Composite 分组展开关联渠道已配置的
// 具体平台），与「可用渠道」页口径一致。
type PlazaGroup struct {
	ID                 int64
	Name               string
	Description        string
	I18n               GroupI18n
	Platform           string
	SubscriptionType   string
	RateMultiplier     float64
	PeakRateEnabled    bool
	PeakStart          string
	PeakEnd            string
	PeakRateMultiplier float64
	IsExclusive        bool
	// 图片按次实付倍率：ImageRateIndependent 为 true 时，图片计费模型的实付
	// = 档位价 × ImageRateMultiplier，不乘分组/用户专属倍率（与计费口径一致）。
	ImageRateIndependent bool
	ImageRateMultiplier  float64
	// 视频独立倍率与图片独立倍率分别配置，开启时覆盖分组/用户专属倍率。
	VideoRateIndependent bool
	VideoRateMultiplier  float64
	// LongContextPricingEnabled 分组是否按上下文长度应用阶梯价；关闭时模型展示的是最低档。
	LongContextPricingEnabled bool
	Models                    []PlazaModel
}

// ModelPlazaService 聚合模型广场数据。
//
// 模型枚举来自渠道配置；token 模型的展示单价与阶梯由 BillingService 的阶梯表
// 查询给出（与扣费走同一条解析链与计费函数），图片/按次模型沿用渠道/分组档位价。
type ModelPlazaService struct {
	channelRepo    ChannelRepository
	groupRepo      GroupRepository
	pricingService *PricingService
	billingService *BillingService
	resolver       *ModelPricingResolver
	// accountRepo 用于取一个该平台的活跃账号，向它拉上游官方价格。
	// 价格不进数据库：WorkBuddy 的私有模型价格只在上游 /v3/config 里，
	// 落库就会过期，所以每次组装广场数据时现取。
	accountRepo AccountRepository
	// upstreamPricing 缓存上游价格，避免每次请求都打上游。
	upstreamPricing *upstreamPricingCache
}

// NewModelPlazaService 创建模型广场服务。
func NewModelPlazaService(
	channelRepo ChannelRepository,
	groupRepo GroupRepository,
	pricingService *PricingService,
	billingService *BillingService,
	resolver *ModelPricingResolver,
	accountRepo AccountRepository,
) *ModelPlazaService {
	return &ModelPlazaService{
		channelRepo:     channelRepo,
		groupRepo:       groupRepo,
		pricingService:  pricingService,
		billingService:  billingService,
		resolver:        resolver,
		accountRepo:     accountRepo,
		upstreamPricing: newUpstreamPricingCache(),
	}
}

// ListGroups 返回模型广场数据：每个活跃分组附带其可用模型与定价。
//
// 模型枚举口径与 ListAvailable 一致（Active 渠道、SupportedModels ∪ 全局定价回落、
// 平台隔离），仅把顶层从渠道换成分组：
//   - 渠道按 lower(name) 排序后遍历，保证同名模型去重结果确定；
//   - 同分组同名模型「先见者胜」，仅当已存条目无定价而新条目有定价时升级替换；
//   - token 模型的单价与阶梯按实收口径合成（见 ResolveContextPricingSchedule），
//     图片计费模型的档位价按实收口径合成（见 plazaImageDisplayPricing）；
//   - 每个模型附带官方参考价（查不到为 nil）；
//   - 只返回 Models 非空的分组；分组按 RateMultiplier 升序（同倍率按名称），
//     组内模型按名称排序。
//
// 可见性过滤（专属分组）不在此层做，由 handler 按登录态裁剪。
func (s *ModelPlazaService) ListGroups(ctx context.Context) ([]PlazaGroup, error) {
	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active groups: %w", err)
	}

	sort.SliceStable(channels, func(i, j int) bool {
		return strings.ToLower(channels[i].Name) < strings.ToLower(channels[j].Name)
	})

	byGroup := make(map[int64]*PlazaGroup, len(groups))
	groupEnt := make(map[int64]*Group, len(groups))
	order := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		byGroup[g.ID] = &PlazaGroup{
			ID:                        g.ID,
			Name:                      g.Name,
			Description:               g.Description,
			I18n:                      g.I18n,
			Platform:                  g.Platform,
			SubscriptionType:          g.SubscriptionType,
			RateMultiplier:            g.RateMultiplier,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			IsExclusive:               g.IsExclusive,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			VideoRateIndependent:      g.VideoRateIndependent,
			VideoRateMultiplier:       g.VideoRateMultiplier,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
		}
		groupEnt[g.ID] = g
		order = append(order, g.ID)
	}

	type modelKey struct {
		platform string
		name     string
	}
	// modelIdx[groupID][platform+modelName] = index into byGroup[groupID].Models
	modelIdx := make(map[int64]map[modelKey]int, len(groups))
	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive {
			continue
		}
		ch.normalizeBillingModelSource()
		supported := ch.SupportedModels()
		// 上游官方价格优先：WorkBuddy 的私有模型没有通用价格库条目，
		// 只有 /v3/config 里的 credits 是权威值。
		for _, gid := range ch.GroupIDs {
			if pg, ok := byGroup[gid]; ok {
				applyUpstreamRates(supported, s.workBuddyUpstreamRates(ctx, pg.Platform))
				break
			}
		}
		fillGlobalPricingFallback(s.pricingService, supported)

		for _, gid := range ch.GroupIDs {
			pg, ok := byGroup[gid]
			if !ok {
				continue
			}
			idx := modelIdx[gid]
			if idx == nil {
				idx = make(map[modelKey]int, len(supported))
				modelIdx[gid] = idx
			}
			for j := range supported {
				m := supported[j]
				if pg.Platform == PlatformComposite {
					if !isConcreteRequestPlatform(m.Platform) {
						continue
					}
				} else if m.Platform != pg.Platform {
					continue
				}
				key := modelKey{platform: m.Platform, name: m.Name}
				if at, seen := idx[key]; seen {
					// 先见者胜；仅当已存条目无定价而新条目有定价时升级。
					if pg.Models[at].Pricing == nil && m.Pricing != nil {
						pg.Models[at].Pricing = m.Pricing
					}
					continue
				}
				idx[key] = len(pg.Models)
				pg.Models = append(pg.Models, PlazaModel{
					Name:     m.Name,
					Platform: m.Platform,
					Pricing:  m.Pricing,
				})
			}
		}
	}

	// 渠道表没有覆盖到的分组：Auto2API 只做网关，渠道由 OAuth 账号直连上游，
	// 管理员不会手工建渠道，渠道表长期为空会让整个广场空着。这类分组直接用
	// 组内可调度账号的 model_mapping 回填模型。
	for _, gid := range order {
		pg := byGroup[gid]
		if len(pg.Models) > 0 {
			continue
		}
		s.fillModelsFromAccounts(ctx, pg)
	}

	officialMemo := make(map[string]*PlazaOfficialPricing)
	out := make([]PlazaGroup, 0, len(order))
	for _, gid := range order {
		pg := byGroup[gid]
		if len(pg.Models) == 0 {
			continue
		}
		// 渠道声明的支持模型不等于账号实际能用的模型：上游常对某些账号收起部分
		// 模型（Trae 的「the model X is not available to this account」）。这里以
		// 分组内可调度账号的 model_mapping 并集为准，让广场只展示真能调用的模型。
		// 取不到任何账号（分组未绑账号）时保留渠道声明，避免空分组被误判成无模型。
		// 空 map = 该分组没有可调度账号（没绑账号，或绑了但全部不可调度），
		// 清空模型——列出来也全都调不通。
		if allowed := s.groupUsableModels(ctx, gid); allowed != nil {
			kept := pg.Models[:0]
			for j := range pg.Models {
				if allowed[strings.ToLower(pg.Models[j].Name)] {
					kept = append(kept, pg.Models[j])
				}
			}
			pg.Models = kept
		}
		// Trae 与 WorkBuddy 的「实际能用」都要靠探测：Trae 目录不带可用性标记
		// （实测 is_invisible_to_user 与能否调用不对应）；WorkBuddy 的 /v3/config
		// 虽只列可用模型，但凭据有问题时（token 签发方与站点不匹配）网关会直接
		// 回 401，模型列表却照样拉得到。探测连续失败达阈值的模型从广场移除。
		if pg.Platform == PlatformTraeCN || pg.Platform == PlatformTraeIntl ||
			pg.Platform == PlatformWorkBuddyCN || pg.Platform == PlatformWorkBuddyIntl {
			kept := pg.Models[:0]
			for j := range pg.Models {
				name := pg.Models[j].Name
				if !TraeModelProbed(pg.Platform, name) || TraeModelAvailable(pg.Platform, name) {
					kept = append(kept, pg.Models[j])
				}
			}
			pg.Models = kept
		}
		if len(pg.Models) == 0 {
			continue
		}
		sort.SliceStable(pg.Models, func(i, j int) bool {
			if pg.Models[i].Name != pg.Models[j].Name {
				return pg.Models[i].Name < pg.Models[j].Name
			}
			return pg.Models[i].Platform < pg.Models[j].Platform
		})
		g := groupEnt[gid]
		for j := range pg.Models {
			s.fillDisplayPricing(ctx, &pg.Models[j], g)
			pg.Models[j].OfficialPricing = s.lookupOfficialPricing(ctx, pg.Models[j].Name, pg.Models[j].Platform, officialMemo)
		}
		out = append(out, *pg)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RateMultiplier != out[j].RateMultiplier {
			return out[i].RateMultiplier < out[j].RateMultiplier
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// fillModelsFromAccounts 用组内可调度账号的 model_mapping 键回填模型列表。
//
// 没有渠道时广场没有模型来源，但账号自带上游给的可用模型映射（Trae/WorkBuddy
// 的 model_mapping 就是账号当前能调用的模型）。平台取分组平台；复合分组无法
// 从分组平台判断模型归属，跳过（复合分组只能靠渠道声明）。
func (s *ModelPlazaService) fillModelsFromAccounts(ctx context.Context, pg *PlazaGroup) {
	if pg == nil || pg.Platform == PlatformComposite {
		return
	}
	accounts, err := s.accountRepo.ListAllWithFilters(ctx, "", "", "", "", pg.ID, "")
	if err != nil || len(accounts) == 0 {
		return
	}
	seen := make(map[string]struct{}, 128)
	names := make([]string, 0, 128)
	for i := range accounts {
		acc := &accounts[i]
		// 与 groupUsableModels 同一口径：只认真正参与调度的账号。
		if acc.Status != StatusActive || !acc.Schedulable {
			continue
		}
		mapping, ok := acc.Credentials["model_mapping"].(map[string]any)
		if !ok {
			continue
		}
		for name := range mapping {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			names = append(names, name)
		}
	}
	for _, name := range names {
		pg.Models = append(pg.Models, PlazaModel{Name: name, Platform: pg.Platform})
	}
}

// fillDisplayPricing 把模型的展示定价换成实收口径：
// token 模型取计费阶梯表（单价与档位均由真实计费函数得出），
// 图片/按次模型（或阶梯表不可用时）沿用渠道定价与分组图片档位价。
func (s *ModelPlazaService) fillDisplayPricing(ctx context.Context, m *PlazaModel, g *Group) {
	if groupPricing := matchGroupModelPricing(g, m.Name); groupPricing != nil {
		m.Pricing = groupPricing
		// 分组模型级固定价就是实收价，不能再被分组图片兜底档位覆盖。
		// 否则模型广场会显示 image_price_1k/2k/4k，而实际按 model_pricing 扣费。
		if groupPricing.BillingMode == BillingModeImage || groupPricing.BillingMode == BillingModePerRequest {
			return
		}
	}
	if s.billingService != nil && s.resolver != nil {
		sched, err := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{
			Model:    m.Name,
			Group:    g,
			Platform: m.Platform,
		})
		if err == nil && sched != nil && len(sched.Tiers) > 0 {
			m.Pricing = plazaPricingFromSchedule(m.Pricing, sched)
			if len(sched.Tiers) > 1 {
				m.LongContextBasis = sched.Basis
			}
			m.TimePricing = sched.TimePricing
			return
		}
	}
	m.Pricing = plazaImageDisplayPricing(m.Pricing, g)
}

// plazaPricingFromSchedule 把阶梯表压成展示用的 ChannelModelPricing：
// 平价取首档单价，多档时 Intervals 逐档给出绝对单价；图片/按次字段沿用原始定价。
func plazaPricingFromSchedule(raw *ChannelModelPricing, sched *ContextPricingSchedule) *ChannelModelPricing {
	out := &ChannelModelPricing{BillingMode: BillingModeToken}
	if raw != nil {
		out.ImageInputPrice = raw.ImageInputPrice
		out.ImageOutputPrice = raw.ImageOutputPrice
		out.PerRequestPrice = raw.PerRequestPrice
		out.ReasoningEffortMultipliers = reasoningEffortMultipliersFromPricing(raw)
	}
	first := sched.Tiers[0]
	out.InputPrice = first.Input
	out.OutputPrice = first.Output
	out.CacheWritePrice = first.CacheWrite
	out.CacheWrite1hPrice = first.CacheWrite1h
	out.CacheWrite12hPrice = first.CacheWrite12h
	out.CacheReadPrice = first.CacheRead
	if len(sched.Tiers) > 1 {
		out.Intervals = plazaIntervalsFromTiers(sched.Tiers)
	}
	return out
}

func plazaIntervalsFromTiers(tiers []ContextPricingTier) []PricingInterval {
	intervals := make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		intervals = append(intervals, PricingInterval{
			MinTokens:          t.MinTokens,
			MaxTokens:          t.MaxTokens,
			TierLabel:          t.Label,
			InputPrice:         t.Input,
			OutputPrice:        t.Output,
			CacheWritePrice:    t.CacheWrite,
			CacheWrite1hPrice:  t.CacheWrite1h,
			CacheWrite12hPrice: t.CacheWrite12h,
			CacheReadPrice:     t.CacheRead,
			SortOrder:          i,
		})
	}
	return intervals
}

// plazaImageDisplayPricing 为图片计费模型合成展示定价，使档位价与实收口径一致：
// 每档（1K/2K/4K）单价 = 分组图片价 > 渠道同档位价 > 渠道默认按次价，无价的档不展示。
// 分组未配任何图片价、或定价非图片模式时原样返回。返回克隆，不修改入参
// （渠道定价指针指向缓存共享数据）。
func plazaImageDisplayPricing(p *ChannelModelPricing, g *Group) *ChannelModelPricing {
	if p == nil || g == nil || p.BillingMode != BillingModeImage {
		return p
	}
	if g.ImagePrice1K == nil && g.ImagePrice2K == nil && g.ImagePrice4K == nil {
		return p
	}
	channelTierPrice := func(label string) *float64 {
		for i := range p.Intervals {
			if p.Intervals[i].TierLabel == label && p.Intervals[i].PerRequestPrice != nil {
				return p.Intervals[i].PerRequestPrice
			}
		}
		return p.PerRequestPrice
	}
	tiers := []struct {
		label      string
		groupPrice *float64
	}{
		{"1K", g.ImagePrice1K},
		{"2K", g.ImagePrice2K},
		{"4K", g.ImagePrice4K},
	}
	clone := *p
	clone.Intervals = make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		price := t.groupPrice
		if price == nil {
			price = channelTierPrice(t.label)
		}
		if price == nil {
			continue
		}
		v := *price
		clone.Intervals = append(clone.Intervals, PricingInterval{
			TierLabel:       t.label,
			PerRequestPrice: &v,
			SortOrder:       i,
		})
	}
	return &clone
}

// lookupOfficialPricing 查询模型的官方参考价（与计费同源：LiteLLM → 内置兜底 → 模型策略），
// 带 memo 避免同名模型重复解析。官方阶梯按无分组、无渠道的口径查阶梯表。
// billingService 为 nil（测试场景）或查不到时返回 nil。
func (s *ModelPlazaService) lookupOfficialPricing(ctx context.Context, modelName, platform string, memo map[string]*PlazaOfficialPricing) *PlazaOfficialPricing {
	if s.billingService == nil {
		return nil
	}
	memoKey := platform + "|" + modelName
	if cached, ok := memo[memoKey]; ok {
		return cached
	}
	var result *PlazaOfficialPricing
	if mp, err := s.billingService.GetModelPricing(modelName); err == nil && mp != nil {
		result = &PlazaOfficialPricing{
			InputPrice:      nonZeroPtr(mp.InputPricePerToken),
			OutputPrice:     nonZeroPtr(mp.OutputPricePerToken),
			CacheWritePrice: nonZeroPtr(mp.CacheCreationPricePerToken),
			CacheReadPrice:  nonZeroPtr(mp.CacheReadPricePerToken),
		}
		// 计费只在支持 5m/1h 分档时使用 1h 价，其余情况 1h 价对用户无意义。
		if mp.SupportsCacheBreakdown {
			result.CacheWrite1hPrice = nonZeroPtr(mp.CacheCreation1hPrice)
		}
		result.CacheWrite12hPrice = mp.CacheCreation12hPricePerToken
		if s.resolver != nil {
			sched, schedErr := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{Model: modelName})
			if schedErr == nil && sched != nil && len(sched.Tiers) > 1 {
				result.Intervals = plazaIntervalsFromTiers(sched.Tiers)
			}
		}
		if result.InputPrice == nil && result.OutputPrice == nil && result.CacheWritePrice == nil &&
			result.CacheWrite1hPrice == nil && result.CacheWrite12hPrice == nil && result.CacheReadPrice == nil && len(result.Intervals) == 0 {
			result = nil
		}
	}
	// 价格表没命中时不再用本地档位表编造单价。
	//
	// 计费侧已改为完全对齐 Magpie：只认上游单次真实积分（见 openai_gateway_usage.go），
	// 拿不到就记 0，不存在按 token 单价折算的路径。广场若继续用档位表生成单价，
	// 展示与实际扣费必然对不上，因此这里保留价格表查不到时的空值（前端显示「-」）。
	memo[memoKey] = result
	return result
}

// groupUsableModels 返回该分组内可调度账号实际支持的模型名集合（小写）。
//
// 只要组内有可调度账号就以其 model_mapping 并集为准；一个都没有时返回 nil，
// 由调用方保留渠道声明的模型列表。
func (s *ModelPlazaService) groupUsableModels(ctx context.Context, groupID int64) map[string]bool {
	// 用 ListAllWithFilters（status 传空 = 不过滤状态）而不是
	// ListSchedulableByGroupID / ListByGroup：后两者都写死 status=active，
	// 账号被禁用后返回空，与「分组没绑账号」无法区分。
	//
	// 分组没有账号时也返回空集合（而非 nil）：模型广场要展示的是「当前实际能用」
	// 的模型，一个账号都没有的分组列出来的模型全都调不通（实测 Trae 国际版账号
	// 被删后广场仍显示 70 个）。
	accounts, err := s.accountRepo.ListAllWithFilters(ctx, "", "", "", "", groupID, "")
	if err != nil || len(accounts) == 0 {
		return map[string]bool{}
	}
	allowed := make(map[string]bool, 128)
	for i := range accounts {
		acc := &accounts[i]
		// 只看真正参与调度的账号：被禁用或不可调度的账号不代表组内能力。
		if acc.Status != StatusActive || !acc.Schedulable {
			continue
		}
		for name := range mappingKeysOf(acc.Credentials) {
			allowed[name] = true
		}
	}
	// 分组绑了账号但一个都不可调度：明确的不可用，返回空集合让调用方清空模型，
	// 而不是回退到渠道声明（那样会列出一堆调用必失败的模型）。
	return allowed
}

// mappingKeysOf 取账号 model_mapping 的键（小写）。凭据里没有该字段时返回空。
func mappingKeysOf(creds map[string]any) map[string]bool {
	out := make(map[string]bool)
	m, ok := creds["model_mapping"].(map[string]any)
	if !ok {
		return out
	}
	for k := range m {
		k = strings.TrimSpace(k)
		if k != "" {
			out[strings.ToLower(k)] = true
		}
	}
	return out
}





