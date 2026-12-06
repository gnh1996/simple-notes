// 构建注入的常量（vite.config.ts 的 define <- git describe / 提交时刻；无 git 时 0.0.0-dev / unknown）。
declare const __APP_VERSION__: string
declare const __APP_BUILD_TIME__: string
