# Sub2API Personal WeChat Pay Handoff

## 2026-06-09 尾差按分窗口随机

- 需求：微信个人码充值尾差按“分”变化。比如用户选择付款 `10.00` 元时，实际待付金额应在 `9.90` 到 `10.09` 之间，而不是固定 `10.00`，也不是一路加到 `10.99`。
- 修改：`backend/internal/service/payment_wechat_personal.go`
  - 新增尾差窗口常量：`-10` 分到 `+9` 分。
  - `adjustWechatPersonalPayAmount()` 现在只在该窗口里挑未占用金额。
  - 候选金额使用随机起点循环扫描，避免第一笔永远落到 `9.90`。
  - 小额金额会跳过 `<=0` 的候选，避免生成 0 元或负数。
- 测试：新增 `backend/internal/service/payment_wechat_personal_test.go`
  - 验证 `10.00` 的固定窗口是 `990..1009` 分，共 20 个候选。
  - 验证小额金额会跳过非正分位。
- 本机验证限制：当前 Windows 环境没有 `go`、`gofmt`、`docker`，WSL 也未安装，因此未能本机执行 `go test`/`gofmt`。文件已按标准 Go 缩进手动检查；建议在有 Go 1.26.4 的环境执行：
  - `cd backend`
  - `go test ./internal/service -run TestWechatPersonalTailCent`
- 备份：
  - `backend/internal/service/payment_wechat_personal.go.bak-20260609-070555-before-wechat-tail-cent-window`
