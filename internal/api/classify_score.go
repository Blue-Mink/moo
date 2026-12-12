package api

import (
	"regexp"
	"strings"
)

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

func normClassText(s string) string {
	s = strings.ToLower(s)
	s = htmlTagRe.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_'
}

func isASCIIWord(s string) bool {
	for i := 0; i < len(s); i++ {
		if !(s[i] >= 'a' && s[i] <= 'z' || s[i] >= '0' && s[i] <= '9' || s[i] == ' ' || s[i] == '-' || s[i] == '.') {
			return false
		}
	}
	return s != ""
}

// hasTerm：中文按子串；英文按词边界（避免 bark 命中 embark、ai 命中 email）。
func hasTerm(text, term string) bool {
	if !isASCIIWord(term) {
		return strings.Contains(text, term)
	}
	idx := 0
	for {
		j := strings.Index(text[idx:], term)
		if j < 0 {
			return false
		}
		j += idx
		left := j == 0 || !isWordByte(text[j-1])
		end := j + len(term)
		right := end == len(text) || !isWordByte(text[end])
		if left && right {
			return true
		}
		idx = end
	}
}

func anyTerm(text string, terms []string) bool {
	for _, t := range terms {
		if hasTerm(text, t) {
			return true
		}
	}
	return false
}

// classifyByRules 0.6.657：加权评分替代「先命中先得」。
// 名称/显示名 6 分、简介 2 分、源标签 4 分；语境词 2/1/1 且不能单独定案。
// 命中身份词（idScore>=2）且总分>=6、领先第二名>=2 才定案，否则弃权交由标签兜底。
func classifyByRules(appName, displayName, desc, labels string) string {
	if i := strings.Index(desc, "<img src='data:"); i >= 0 {
		desc = desc[:i]
	}
	name := normClassText(appName + " " + displayName)
	text := normClassText(desc)
	label := normClassText(labels)

	// —— 否定规则（优先于评分）——
	// 电视/IPTV/录制电视：没有摄像头/NVR 证据就不算安防（Tvheadend 案例）。
	tv := anyTerm(name+" "+text, []string{"电视", "iptv", "epg", "tuner", "tvheadend", "数字录像机", "电视流媒体", "直播源"})
	cam := anyTerm(name+" "+text, classifyIdentity("surveillance"))
	if tv && !cam {
		return "media"
	}
	// 显示器/背光/风扇/电源管理：不是服务器监控（fn-monitor、Lenovo OLED 案例）。
	hw := anyTerm(name+" "+text, []string{"显示器", "背光", "风扇", "电源管理", "oled", "温控"})
	srvMon := anyTerm(name+" "+text, []string{"服务器监控", "系统监控", "资源监控", "uptime", "监控面板", "监控系统"})
	if hw && !srvMon {
		return "driver"
	}
	// 相机 USB 备份/相册归档：不是视频监控（cameraimport 案例）。
	if anyTerm(name+" "+text, []string{"相机", "存储卡"}) && anyTerm(name+" "+text, []string{"备份", "归档", "相册"}) && !cam {
		return "photo"
	}

	type scored struct {
		key   string
		score int
		id    int
	}
	best, second := scored{}, scored{}
	for _, lex := range classifyLexicons {
		s, id := 0, 0
		for _, t := range lex.identity {
			// 名称用子串（产品名常粘连数字：pgadmin4/adguardhome/1panel）；
			// 简介用词边界，避免英文短词误撞。
			if strings.Contains(name, t) {
				s += 6
				id += 6
			} else if hasTerm(text, t) {
				s += 3
				id += 3
			}
			if hasTerm(label, t) {
				s += 4
				id += 4
			}
		}
		for _, t := range lex.context {
			if hasTerm(name, t) {
				s += 2
			}
			if hasTerm(text, t) {
				s++
			}
			if hasTerm(label, t) {
				s++
			}
		}
		if s > best.score {
			second = best
			best = scored{lex.key, s, id}
		} else if s > second.score {
			second = scored{lex.key, s, id}
		}
	}
	if best.score >= 5 && best.id >= 3 && best.score-second.score >= 2 {
		return best.key
	}
	return ""
}

func classifyIdentity(key string) []string {
	for _, lex := range classifyLexicons {
		if lex.key == key {
			return lex.identity
		}
	}
	return nil
}
