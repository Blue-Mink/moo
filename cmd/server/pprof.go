package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// pprof 安全加固（2026-11-28，安全审核 P1）：默认**不监听**，排障时按需开启。
//
// 历史：0.6.312 起默认在 127.0.0.1:38101 挂 net/http/pprof，且无任何鉴权。
// 回环不是安全边界——同机任意 UID（其它 FPK 应用、host 网络容器、低权 SSH
// 账号）都能读到协程栈 / 堆采样 / 启动参数，属攻击链里的侦察工具。故默认关闭。
//
// 开启方式（二者任一，环境变量优先）：
//  1. 环境变量 MOO_PPROF_PORT=<port>（开发 / 手动启动；=0 或 =off 显式关闭）
//  2. 数据目录标记文件 pprof.enable（fnOS 上应用中心拉起的进程拿不到自定义
//     环境变量，故用文件开关）：内容为空 = 38101，也可写成端口号。
//
// addr 为空表示不监听；why 供日志说明原因（排障时用来确认开关是否生效）。
func pprofListenAddr(env func(string) string, readFile func(string) ([]byte, error), dataDir string) (addr, why string) {
	if v := strings.TrimSpace(env("MOO_PPROF_PORT")); v != "" {
		if v == "0" || strings.EqualFold(v, "off") {
			return "", "MOO_PPROF_PORT=0（显式关闭）"
		}
		if p, ok := validPprofPort(v); ok {
			return "127.0.0.1:" + p, "MOO_PPROF_PORT=" + p
		}
		return "", "MOO_PPROF_PORT 非法（" + v + "），保持关闭"
	}
	path := filepath.Join(dataDir, "pprof.enable")
	raw, err := readFile(path)
	if err != nil {
		return "", "未开启（无标记文件 " + path + "）"
	}
	v := strings.TrimSpace(string(raw))
	if v == "" {
		return "127.0.0.1:38101", "标记文件 " + path + "（默认端口 38101）"
	}
	if p, ok := validPprofPort(v); ok {
		return "127.0.0.1:" + p, "标记文件 " + path + "（端口 " + p + "）"
	}
	return "", "标记文件 " + path + " 内容非法（" + v + "），保持关闭"
}

// validPprofPort 只接受 1024-65535 的十进制端口（与向导端口校验同口径）。
func validPprofPort(s string) (string, bool) {
	if s == "" || len(s) > 5 {
		return "", false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1024 || n > 65535 {
		return "", false
	}
	return strconv.Itoa(n), true
}

// pprofEnabled 生产入口：读真实环境与数据目录。
func pprofEnabled(dataDir string) (addr, why string) {
	return pprofListenAddr(os.Getenv, os.ReadFile, dataDir)
}
