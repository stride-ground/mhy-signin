package buildinfo

// ServiceName 是服务在发现文档中的对外名称。
const ServiceName = "mhy-signin"

// Version 必须与仓库根目录 VERSION 文件保持一致；
// version_test.go 会校验二者同步，release 准备时同步修改两处。
const Version = "0.10.0"
