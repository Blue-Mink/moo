package api

import "testing"

// 0.6.657 分类金标集：只测「评分规则」本身（不含精选表），每条对应一个真实误判或
// 高频应用。规则改动若破坏其中任何一条，`go test ./internal/api` 直接失败。
func TestClassifyGoldenSet(t *testing.T) {
	cases := []struct{ name, display, desc, labels, want string }{
		// 电视录像不是安防（Tvheadend）
		{"Tvheadend", "Tvheadend", "领先的 Linux 电视流媒体服务器和数字录像机，可录制流媒体保存至本地。", "原生,录制,工具", "media"},
		// 系统/网络监控不是安防
		{"hostmon", "hostmon", "实时采集本机 CPU/内存/GPU/磁盘/网络，为局域网副屏提供监控页面。", "系统工具", "monitoring"},
		{"netwatch", "netwatch", "实时网络流量监控工具，监控接口带宽、活跃连接、进程流量、协议分布。", "系统工具", "network"},
		// 相机 USB 备份是相册，不是监控
		{"cameraimport", "cameraimport", "相机插上 NAS 的 USB 口就自动备份进相册，按拍摄年月归档。", "系统工具", "photo"},
		// 显示器/风扇/电源设置不是服务器监控
		{"fn-monitor", "fn-monitor", "显示器/电源设置应用，用于配置系统的显示器和电源选项。", "工具", "driver"},
		{"Lenovo_OLED_Panel_Control", "Lenovo_OLED_Panel_Control", "支持风扇智能温控、OLED 屏幕与背光调节。", "", "driver"},
		{"coolercontrol", "coolercontrol", "Linux 风扇与散热设备监控控制面板。", "", "driver"},
		// 数据库客户端
		{"phpMyAdmin", "phpMyAdmin", "MySQL 数据库的图形化管理工具，通过浏览器管理数据库。", "系统工具", "database"},
		{"fn-adminer", "fn-adminer", "Adminer 数据库管理工具，支持 MySQL/PostgreSQL/SQLite。", "编程开发", "database"},
		{"MySQL8", "MySQL8", "MySQL 是一个关系型数据库管理系统。", "编程开发,数据库", "database"},
		{"fn-pgadmin4", "fn-pgadmin4", "pgAdmin 是 PostgreSQL 的图形化管理工具。", "工具", "database"},
		// 监控 / 通讯 / 虚拟化 / 安防
		{"grafana", "grafana", "用于指标、日志与追踪数据可视化的开源平台，支持 Prometheus。", "工具", "monitoring"},
		{"fn-uptime-kuma", "fn-uptime-kuma", "自托管监控工具，跟踪服务在线状态与响应时间。", "", "monitoring"},
		{"Ntfy", "Ntfy", "通过 HTTP 推送通知的自托管服务。", "工具", "messaging"},
		{"Gotify", "Gotify", "一个用于发送和接收消息的简单服务器。", "", "messaging"},
		{"mattermost", "mattermost", "企业级即时通讯平台，Slack 的开源替代方案。", "", "messaging"},
		{"Podman", "Podman", "使用 Podman 管理容器、Pod 和镜像。", "工具", "virtualization"},
		{"frigate", "frigate", "开源的家庭监控 NVR，具备 AI 目标检测。", "摄影摄像", "surveillance"},
		{"onvif-nvr", "onvif-nvr", "ONVIF 网络视频录像机，支持摄像头与 RTSP 直连。", "摄影摄像", "surveillance"},
		// 描述里提到数据库 ≠ 数据库应用
		{"fn-affine", "AFFiNE", "集成文档、白板与数据库的知识管理平台。", "系统工具", "efficiency"},
		{"blinko", "Blinko", "自托管笔记与速记应用，数据存在自己的 PostgreSQL 里。", "content", "efficiency"},
		{"homeledger", "家庭记账", "家庭财务管理系统，数据保存在本机。", "", "lifestyle"},
		{"chaimi-ledger", "柴米记账", "家庭记账本，支付宝、微信账单直接导入。", "", "lifestyle"},
		{"bingwallpaper", "必应壁纸", "每天自动抓取必应首页 4K 壁纸保存到 NAS。", "", "efficiency"},
		{"familyhub", "我们一家", "家庭共享生活管家：待办、日历、纪念日。", "", "lifestyle"},
		{"genealogy", "家族云谱", "家谱工具，本地运行。", "", "lifestyle"},
		{"discuz-x5", "Discuz! X5", "中文社区论坛建站系统，内置 MariaDB。", "", "devtools"},
		{"flatcms", "FlatCMS", "极速建站创建网站，支持 CMS 分发内容。", "", "devtools"},
		// 附带通知/聊天 ≠ 通讯应用
		{"fn-showdoc", "ShowDoc", "在线文档与 API 文档管理工具，支持 Markdown 与团队协作。", "系统工具", "efficiency"},
		{"fn-changedetectionio", "changedetection.io", "网站变更检测、网站观察、补货监控和通知服务。", "", "monitoring"},
		{"fn-hermes-agent", "Hermes Agent", "自我改进的 AI 代理，支持学习循环与技能创建。", "", "ai"},
		{"zxdesk", "ZXDesk", "私有化数据工作台：随手记、番茄钟、日程表、课表。", "", "efficiency"},
		{"fnblackboard", "喵咪小黑板", "记下现在、照顾以后的家庭留言板。", "", "lifestyle"},
		{"r1-frontscreen", "R1 前置屏", "海康 R1 前置触摸屏管理，CPU 与硬盘风扇自动调速、背光调节。", "", "driver"},
		{"dianciniu", "电磁牛", "Telegram 里的 NAS 下载入口，支持磁力链、种子文件。", "", "download"},
		{"FnMessageBot", "FnMessageBot", "飞牛日志监控机器人，实时监控系统事件并推送。", "", "monitoring"},
		// 备份 CLI / 路由器扫描 / 唤醒
		{"pbs-cli", "Proxmox Backup Client", "官方 Proxmox Backup Client 静态命令行工具。", "", "backup"},
		{"com.yi.openwrt", "OpenWrt 路由扫描", "自动扫描内网 OpenWrt / iStoreOS 路由器，一键打开 LuCI。", "", "network"},
		{"ShanYu-Collection", "山屿智控", "局域网唤醒、远程关机与广播指令中心。", "", "network"},
		{"VNT2S", "VNT2S", "虚拟网络服务器（VNT 组网服务端）管理应用。", "系统工具", "network"},
		{"fn-knock", "敲门", "面向 NAS 与家庭服务器的安全网关：反向代理、DDNS、防火墙联动。", "系统工具", "network"},
		{"fnSwitch", "希力威视 NMS", "交换机集中管理：设备发现、状态监控、配置下发。", "", "network"},
		// 正常大盘用例
		{"jellyfin", "Jellyfin", "自由开源的媒体服务器，管理和播放电影、剧集、音乐。", "", "media"},
		{"qBittorrent", "qBittorrent", "轻量级 BitTorrent 下载客户端。", "", "download"},
		{"Immich", "Immich", "高性能自托管照片和视频备份方案。", "", "photo"},
		{"1Panel", "1Panel", "现代化 Linux 服务器运维管理面板。", "", "devtools"},
		{"nginx", "Nginx", "高性能 Web 服务器与反向代理。", "", "devtools"},
		{"AdGuardHome", "AdGuardHome", "网络广告拦截与 DNS 服务。", "", "network"},
		{"wireguard", "WireGuard", "现代 VPN 隧道服务。", "", "network"},
		{"alist", "AList", "支持多种网盘的文件列表与挂载服务。", "", "backup"},
		{"navidrome", "Navidrome", "自托管音乐服务器。", "", "media"},
		{"sonarr", "Sonarr", "剧集自动下载与管理工具。", "", "automation"},
		{"bazarr", "Bazarr", "自动下载与管理字幕。", "", "automation"},
		{"palworld", "Palworld", "幻兽帕鲁游戏服务器。", "", "game"},
		{"minecraft", "Minecraft", "我的世界游戏服务器。", "", "game"},
		{"open-webui", "Open WebUI", "面向大模型的 Web 聊天界面。", "", "ai"},
		{"ollama", "Ollama", "本地大语言模型推理服务。", "", "ai"},
		{"comfyui", "ComfyUI", "文生图工作流界面。", "", "ai"},
		{"photoprism", "PhotoPrism", "AI 照片管理服务器。", "", "photo"},
		{"calibre-web", "Calibre-Web", "电子书阅读与图书管理。", "", "lifestyle"},
		{"Home-Assistant", "Home Assistant", "开源智能家居自动化平台。", "生活服务", "lifestyle"},
		{"vaultwarden", "Vaultwarden", "轻量密码管理服务器。", "", "efficiency"},
		{"filebrowser", "FileBrowser", "网页文件管理器。", "", "efficiency"},
		{"nodejs_v22", "Nodejs_v22", "Nodejs 是一个免费、开源、跨平台的 JavaScript 运行时环境。", "", "devtools"},
		{"java-11-openj9", "Java 11", "Java 运行时环境（JRE）与 OpenJDK。", "", "devtools"},
		{"fn-dashy", "Dashy", "可自托管的个人导航面板，集中整理常用服务入口。", "", "efficiency"},
		{"FnCal", "FnCal", "本地优先的日历应用，自带 CalDAV 服务。", "", "efficiency"},
		{"fn-wordpress", "WordPress", "广泛使用的内容管理系统，用于搭建博客与网站。", "", "devtools"},
		{"fn-discuz", "Discuz!", "经典的社区论坛系统，支持版块、用户组与插件。", "", "devtools"},
		{"fn-cordys-crm", "Cordys CRM", "开源的客户关系管理系统，提供线索、商机与客户管理。", "", "efficiency"},
		{"fn-metabase", "Metabase", "开源 BI 工具，无需 SQL 即可做数据查询与可视化看板。", "", "database"},
		{"fn-emlog", "Emlog Pro", "轻量的 PHP 博客系统，提供文章、分类与插件管理。", "", "devtools"},
		{"hotdownloader", "HotDownloader", "音乐下载工具：多音源搜索、歌单导入与批量下载。", "", "download"},
	}
	for _, c := range cases {
		got := classifyByRules(c.name, c.display, c.desc, c.labels)
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
