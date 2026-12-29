# 浏览器布局验收

在 server 目录构建后，以测试环境安装的 Playwright（不作为网关运行时依赖）执行：

```sh
npm ci
npm run build
npm install --no-save --package-lock=false playwright
npx playwright install chromium
node test/browser/admin-layout.cjs
```

也可设置 `CHROMIUM_PATH` 使用本机已有 Chromium；设置 `DESKPING_SCREENSHOTS` 为输出目录，可保存 1080p 与 4K 实际网页截图。脚本创建临时数据库、回环网关、模拟 WS 客户端与通知，不访问现网。验证窗口调整、桌面主要列表填充首屏、紧凑/移动端滚动、表格滚到末尾及审计折叠后日志扩展。浏览器/数据均在执行结束后清理。
