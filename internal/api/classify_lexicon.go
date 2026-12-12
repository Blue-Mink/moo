package api

// classifyLex（0.6.657）：分类词表拆成「身份词」与「语境词」。
// identity = 应用的主用途/产品身份，可在名称、首段简介、标签上定案；
// context = 基础设施或附带功能（数据库/通知/监控/容器/虚拟机/AI/下载），
// 只能加分，不能单独定案——这是 0.6.656 误判（Tvheadend、fn-affine 等）的根因。
type classifyLex struct {
	key      string
	identity []string
	context  []string
}

var classifyLexicons = []classifyLex{
	{"surveillance", []string{
		"视频监控", "安防监控", "监控录像", "网络摄像机", "摄像头接入", "摄像头管理",
		"nvr", "onvif", "rtsp", "cctv", "gb28181", "录像回放", "监控回放",
		"frigate", "easynvr", "可视对讲", "门禁",
	}, []string{"监控", "录像", "摄像"}},
	{"database", []string{
		"数据库服务器", "数据库管理系统", "数据库管理工具", "数据库客户端",
		"关系型数据库", "时序数据库", "数据库运维", "数据库网关", "数据库问答",
		"mysql", "mariadb", "postgresql", "postgres", "mongodb", "redis",
		"sqlite", "pgadmin", "phpmyadmin", "adminer", "dbhub", "influxdb",
		"nocodb", "bytebase", "dbx", "dbland", "sqlbot",
		"metabase", "bi 工具"}, []string{"数据库", "sql"}},
	{"monitoring", []string{
		"服务器监控", "系统监控", "运维监控", "可用性监控", "资源监控", "状态监控",
		"监控面板", "监控系统", "监控告警", "告警平台", "健康检查", "变更检测",
		"探针", "uptime", "zabbix", "grafana", "prometheus", "loki", "netdata",
		"beszel", "komari", "nezha", "gatus", "glances", "node exporter", "监控页面", "日志监控", "副屏", "补货监控"}, []string{"监控", "告警"}},
	{"messaging", []string{
		"消息推送", "推送服务", "通知服务", "即时通讯", "聊天服务器", "聊天室",
		"团队协作", "语音通讯", "webhook", "bark", "gotify", "ntfy",
		"teamspeak", "vocechat", "mattermost", "rocketchat", "matrix",
		"synapse", "tailchat", "telegram",
	}, []string{"通知", "推送", "聊天", "通讯", "消息"}},
	{"virtualization", []string{
		"虚拟机管理", "虚拟化平台", "容器管理", "容器面板", "docker 管理",
		"docker 面板", "podman", "proxmox", "lxc", "lxd", "kvm", "qemu",
		"istoreos vm", "虚拟机镜像", "虚拟机监控",
	}, []string{"容器", "虚拟机", "虚拟化", "docker"}},
	{"ai", []string{
		"大模型", "大语言模型", "文生图", "图生图", "文生视频", "语音合成",
		"语音识别", "智能体", "机器学习", "深度学习", "人工智能", "换脸",
		"音色克隆", "ai聊天", "ai助手", "ai助理", "ai绘画", "ai绘图", "ai翻译",
		"openai", "anthropic", "open-webui", "stable diffusion", "sd-webui",
		"comfyui", "whisper", "ollama", "dify", "vllm", "midjourney",
		"langchain", "deepseek", "chatbox", "lm studio", "llm", "hermes agent"}, []string{"ai", "gpt", "tts", "asr", "mcp", "agent"}},
	{"automation", []string{
		"sonarr", "radarr", "lidarr", "readarr", "bazarr", "tautulli",
		"jackett", "prowlarr", "chinesesubfinder", "auto-bangumi",
		"autobangumi", "bangumi", "追番", "影视自动化", "字幕", "索引器",
		"自动录制", "直播录制",
	}, []string{"媒体库", "自动下载"}},
	{"browser", []string{
		"网页浏览器", "浏览器内核", "浏览器扩展", "无头浏览器", "web browser",
		"headless browser", "firefox", "chromium", "vivaldi",
	}, []string{"浏览器"}},
	{"game", []string{
		"游戏", "棋牌", "麻将", "小游戏", "网页游戏", "游戏串流", "minecraft",
		"我的世界", "palworld", "mcsmanager", "gsmanager",
	}, []string{"game", "steam"}},
	{"photo", []string{
		"相册", "照片", "图库", "图片管理", "摄影", "影像管理", "图片托管",
		"immich", "photoprism", "photostudio", "人脸识别相册", "照片备份",
	}, []string{"图片", "相机", "影像"}},
	{"media", []string{
		"jellyfin", "emby", "plex", "kodi", "airplay", "chromecast", "komga",
		"kavita", "sunshine", "navidrome", "koel", "流媒体服务器", "媒体服务器",
		"音乐服务器", "播放器", "在线播放", "影音", "影视", "电影", "音乐",
		"电视", "iptv", "epg", "tvheadend", "电台", "收音机", "投屏", "追剧",
		"观影", "弹幕", "直播",
		"播放站", "视频浏览器", "影视聚合"}, []string{"媒体", "视频", "音频"}},
	{"network", []string{
		"vpn", "v2ray", "clash", "shadowsocks", "wireguard", "tailscale",
		"zerotier", "frp", "cloudflared", "内网穿透", "隧道", "组网", "虚拟网络",
		"路由", "软路由", "旁路由", "防火墙", "广告拦截", "测速", "交换机",
		"网络流量", "网络监控", "网络检测", "网络拓扑", "ddns", "dns",
		"adguard", "pihole", "mosdns", "smartdns", "mihomo", "easytier",
		"netbird", "headscale", "wg-easy", "远程桌面", "rustdesk", "唤醒",
		"安全网关", "nms", "流量监控", "远程关机"}, []string{"网络", "代理"}},
	{"download", []string{
		"离线下载", "种子", "磁力", "下载器", "下载入口", "aria2", "qbittorrent",
		"qbit", "transmission", "torrent", "emule", "sabnzbd", "nzb",
		"迅雷", "xunlei", "motrix", "yt-dlp", "m3u8",
		"downloader", "音乐下载"}, []string{"下载", "上传", "传输", "bt"}},
	{"backup", []string{
		"备份", "网盘", "云盘", "云存储", "快照", "私有云", "alist", "nextcloud",
		"seafile", "syncthing", "resilio", "rclone", "backup client", "restic", "borg", "pbs"}, []string{"同步"}},
	{"devtools", []string{
		"代码托管", "开发环境", "编程", "终端", "ssh 客户端", "nginx", "caddy",
		"traefik", "web 服务器", "反向代理", "服务器面板", "运维面板", "堡垒机",
		"应用商店", "应用仓库", "软件仓库", "gitea", "forgejo", "code-server",
		"vscode", "jenkins", "runner", "ci/cd", "git", "建站", "社区论坛", "cms", "服务器运维", "运维管理面板", "内容管理系统", "博客系统", "博客", "论坛", "运行时", "jre", "jdk", "nodejs", "node.js", "java runtime", "python 运行时", "golang", "php 运行时", "解释器"}, []string{"开发", "服务器", "面板", "运维", "工具"}},
	{"lifestyle", []string{
		"记账", "预算", "日记", "家谱", "家庭", "阅读", "图书", "电子书", "漫画",
		"有声书", "健身", "健康", "菜谱", "食谱", "亲子", "旅行", "智能家居",
		"家居", "生活", "家庭共享", "家谱工具", "家庭留言板"}, []string{"课程", "学习"}},
	{"efficiency", []string{
		"笔记", "文档", "知识库", "白板", "画板", "剪贴板", "文件管理",
		"文件预览", "密码管理", "邮件", "书签", "简历", "问卷", "思维导图",
		"工作台", "便笺", "速记", "壁纸", "压缩", "清理", "日历", "notion", "obsidian",
		"markdown", "wiki", "todo", "notepad", "api 文档", "番茄钟", "filebrowser", "vaultwarden", "导航面板", "导航页", "服务入口", "caldav", "crm", "客户关系管理", "图片压缩", "压缩工具"}, []string{"办公", "效率", "工具箱", "编辑"}},
	{"driver", []string{
		"驱动程序", "显卡驱动", "网卡驱动", "内核驱动", "内核模块", "固件",
		"风扇控制", "温控", "背光", "电源管理", "显示器设置", "nvidia", "rocm",
		"dkms", "guest agent",
	}, []string{"驱动", "硬件"}},
}
