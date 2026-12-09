package service

// 积分计费口径：完全对齐 Magpie。
//
// Magpie（自建同源网关）的实测口径是：
//   - 每个请求的 credits 直接取上游返回值，上游没给就记 0；
//   - 不做 token × 单价的本地估算，也没有任何档位表兜底；
//   - 账号额度层（quotas.json 的 Credits used/total）只反映整包余额，
//     与单请求 credits 无关，不参与记账。
//
// 因此 Auto2API 不再保留本地积分档位表：所有自有平台
// （WorkBuddy 国内/国际、Trae 国内/国际）一律只用上游单次真实积分出账，
// 拿不到就记 0，避免两套口径互相打架。

// creditsPerUSD 是上游积分与美元的换算比率：1 美元 = 100 积分。
//
// 只用于记账单位换算（账单 USD 字段 × 100 = 积分），不参与任何价格估算。
const creditsPerUSD = 100.0

// isOwnedCreditPlatform 判断平台是否属于自有平台（WorkBuddy / Trae）。
//
// 这些平台统一走「上游积分透传」记账；拿不到上游积分时记 0，不做本地估算。
func isOwnedCreditPlatform(platform string) bool {
	switch platform {
	case PlatformWorkBuddyCN, PlatformWorkBuddyIntl,
		PlatformTraeCN, PlatformTraeIntl:
		return true
	}
	return false
}
