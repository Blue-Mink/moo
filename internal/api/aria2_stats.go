package api

import (
	"net/http"

	"moo/internal/task"
)

// aria2StatsGet GET /api/aria2/stats（admin，0.6.686 后续批次 P1-4）。
// 汇总下载引擎的 aria2 尝试/成功/失败/回退计数、最近回退原因，以及受保护
// 出站代理的放行/拒绝计数——回退与拦截不再只能翻日志才知道。
func (s *Server) aria2StatsGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	resp := map[string]any{"aria2_available": false}
	var eng *task.Engine
	if s.Tasks != nil {
		eng = s.Tasks.Engine
	}
	if eng == nil {
		resp["error"] = "任务引擎未初始化"
		writeJSON(w, resp)
		return
	}
	st := eng.Stats()
	resp["aria2_available"] = eng.Aria2Bin != ""
	resp["aria2_conn"] = eng.Aria2Conn
	resp["min_aria2_bytes"] = eng.MinAria2Bytes
	resp["attempts"] = st.Aria2Attempts
	resp["success"] = st.Aria2Success
	resp["failed"] = st.Aria2Failed
	resp["fallbacks"] = st.Aria2Fallback
	resp["last_fallback"] = st.LastFallback
	if st.Egress != nil {
		resp["egress"] = st.Egress
	}
	resp["egress_protected"] = st.Egress != nil
	writeJSON(w, resp)
}
