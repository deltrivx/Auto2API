-- 物理删除两张遗留的本地积分/限额表（删除前清点均为 0 行）。
--
-- 背景：Auto2API 的积分口径已完全对齐 Magpie——账号积分与余额直接展示
-- 上游额度窗口（limit / used / 剩余百分比），单次调用的消耗直接取上游返回的
-- credits。因此这两张本地表不再有任何数据来源，保留只会让人误以为本地还在
-- 记账，与「网关只做服务、不自建计费」的定位冲突：
--   * workbuddy_credit_history：按天汇总的积分历史。读路径已改为由
--     usage_logs 的实扣金额聚合（趋势图数据源不变，只是不再有第二份汇总表）；
--   * user_platform_quotas：用户×平台本地限额。与上游额度窗口重复，
--     该限制本身已下线，计费守卫不再写入。
--
-- 迁移可重复执行。

DROP TABLE IF EXISTS workbuddy_credit_history;
DROP TABLE IF EXISTS user_platform_quotas;
