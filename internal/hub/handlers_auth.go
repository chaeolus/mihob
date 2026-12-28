package hub

import (
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
)

// Precomputed dummy bcrypt hash so unknown-username logins spend comparable CPU time.
var dummyBcryptHash, _ = crypto.HashPassword("mihob-dummy-timing-shield-never-matches")

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIPKey(r)
	now := time.Now()
	if s.loginLimiter != nil {
		if allowed, retrySec := s.loginLimiter.Allow(ip, now); !allowed {
			writeRateLimited(w, retrySec)
			return
		}
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	admin, err := s.store.GetAdminByUsername(req.Username)
	valid := false
	if err != nil || admin == nil {
		_ = crypto.CheckPassword(dummyBcryptHash, req.Password)
	} else {
		valid = crypto.CheckPassword(admin.PasswordHash, req.Password)
	}
	if !valid {
		if s.loginLimiter != nil {
			s.loginLimiter.RecordFailure(ip, now)
		}
		if s.notify != nil {
			s.notify.NotifyAdminLoginFailed(req.Username, r.RemoteAddr)
		}
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if s.loginLimiter != nil {
		s.loginLimiter.RecordSuccess(ip)
	}
	tok, err := crypto.SignAdminJWT(s.getJWTSecret(), admin.ID, admin.Username, 7*24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to sign token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": tok,
		"admin": admin,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	claims := getAdminClaims(r)
	admin, err := s.store.GetAdminByID(claims.AdminID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "admin not found")
		return
	}
	writeJSON(w, http.StatusOK, admin)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	ip := clientIPKey(r)
	now := time.Now()
	if s.passwordLimiter != nil {
		if allowed, retrySec := s.passwordLimiter.Allow(ip, now); !allowed {
			writeRateLimited(w, retrySec)
			return
		}
	}
	claims := getAdminClaims(r)
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.NewPassword) < 6 {
		writeError(w, http.StatusBadRequest, "新密码长度至少 6 位")
		return
	}
	if len(req.NewPassword) > 72 {
		writeError(w, http.StatusBadRequest, "新密码长度不能超过 72 字节")
		return
	}
	admin, err := s.store.GetAdminByID(claims.AdminID)
	if err != nil || !crypto.CheckPassword(admin.PasswordHash, req.OldPassword) {
		if s.passwordLimiter != nil {
			s.passwordLimiter.RecordFailure(ip, now)
		}
		writeError(w, http.StatusBadRequest, "当前密码不正确")
		return
	}
	if s.passwordLimiter != nil {
		s.passwordLimiter.RecordSuccess(ip)
	}
	if err := s.store.UpdateAdminPassword(admin.ID, req.NewPassword); err != nil {
		writeError(w, http.StatusInternalServerError, "更新密码失败")
		return
	}
	// Rotate JWT signing secret so all previously issued sessions are invalidated immediately
	newSecret, err := s.rotateJWTSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "重置会话密钥失败")
		return
	}
	newToken, err := crypto.SignAdminJWT(newSecret, admin.ID, admin.Username, 7*24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "签发新会话失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"token":  newToken,
	})
}

var adminUsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`)

func (s *Server) handleChangeUsername(w http.ResponseWriter, r *http.Request) {
	ip := clientIPKey(r)
	now := time.Now()
	if s.passwordLimiter != nil {
		if allowed, retrySec := s.passwordLimiter.Allow(ip, now); !allowed {
			writeRateLimited(w, retrySec)
			return
		}
	}
	claims := getAdminClaims(r)
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewUsername     string `json:"new_username"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	newUsername := strings.TrimSpace(req.NewUsername)
	if !adminUsernamePattern.MatchString(newUsername) {
		writeError(w, http.StatusBadRequest, "用户名需为 3-32 位字母、数字、点、下划线或连字符")
		return
	}
	admin, err := s.store.GetAdminByID(claims.AdminID)
	if err != nil || !crypto.CheckPassword(admin.PasswordHash, req.CurrentPassword) {
		if s.passwordLimiter != nil {
			s.passwordLimiter.RecordFailure(ip, now)
		}
		writeError(w, http.StatusBadRequest, "当前密码不正确")
		return
	}
	if s.passwordLimiter != nil {
		s.passwordLimiter.RecordSuccess(ip)
	}
	if newUsername == admin.Username {
		writeError(w, http.StatusBadRequest, "新用户名不能与当前用户名相同")
		return
	}
	if existing, err := s.store.GetAdminByUsername(newUsername); err == nil && existing != nil && existing.ID != admin.ID {
		writeError(w, http.StatusConflict, "用户名已被占用")
		return
	}
	if err := s.store.UpdateAdminUsername(admin.ID, newUsername); err != nil {
		writeError(w, http.StatusInternalServerError, "更新用户名失败")
		return
	}
	newSecret, err := s.rotateJWTSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "重置会话密钥失败")
		return
	}
	newToken, err := crypto.SignAdminJWT(newSecret, admin.ID, newUsername, 7*24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "签发新会话失败")
		return
	}
	updatedAdmin, err := s.store.GetAdminByID(admin.ID)
	if err != nil {
		admin.Username = newUsername
		updatedAdmin = admin
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"token":  newToken,
		"admin":  updatedAdmin,
	})
}

func (s *Server) parseDashboardWindow(r *http.Request) (db.TrafficWindow, error) {
	rangeKey := r.URL.Query().Get("range")
	start := r.URL.Query().Get("start")
	end := r.URL.Query().Get("end")
	tzName, loc := s.store.GetEffectiveLocation()
	w, err := db.ResolveTrafficWindow(rangeKey, start, end, loc, time.Now().UTC())
	if err != nil {
		return db.TrafficWindow{}, err
	}
	w.TimezoneName = tzName
	return w, nil
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.store.ListNodes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	users, err := s.store.ListUsersRaw()
	if err != nil {
		writeInternalError(w, "dashboard.list_users", err)
		return
	}
	certs, err := s.store.ListCertificates()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	win, err := s.parseDashboardWindow(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	series, err := s.store.QueryTrafficSeries(win)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	buckets := make([]string, len(series))
	for i, pt := range series {
		buckets[i] = pt.Bucket
	}
	nodeTrafficSeries, err := s.store.QueryNodeTrafficSeries(win, buckets, nil, 5)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	userTrafficSeries, err := s.store.QueryUserTrafficSeries(win, buckets, nil, 5)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	nodeTraffic, err := s.store.QueryNodeTrafficByRange(win, 10)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	userTraffic, err := s.store.QueryUserTrafficByRange(win, 10)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	protocolTraffic, err := s.store.QueryProtocolTrafficByRange(win)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	now := time.Now().UTC()
	var onlineNodes, totalConnections, expiringSoonNodes int
	var totalUpRate, totalDownRate, totalNodeTraffic int64
	nodeExpiryWindow := now.Add(14 * 24 * time.Hour)
	for i := range nodes {
		s.ws.EnrichNode(&nodes[i])
		if nodes[i].Online {
			onlineNodes++
		}
		if nodes[i].ExpireAt != nil && nodes[i].ExpireAt.Before(nodeExpiryWindow) {
			expiringSoonNodes++
		}
		totalConnections += nodes[i].ActiveConnections
		totalUpRate += nodes[i].UpRate
		totalDownRate += nodes[i].DownRate
		totalNodeTraffic += nodes[i].TrafficUsed
	}

	var activeUsers, expiringSoonUsers int
	expiringWindow := now.Add(7 * 24 * time.Hour)
	topUsers := make([]model.User, 0, len(users))
	for _, u := range users {
		if u.IsActive(now) {
			activeUsers++
		}
		if u.ExpireAt != nil && u.ExpireAt.After(now) && u.ExpireAt.Before(expiringWindow) {
			expiringSoonUsers++
		}
		topUsers = append(topUsers, u)
	}
	sort.Slice(topUsers, func(i, j int) bool {
		return topUsers[i].TrafficUsed > topUsers[j].TrafficUsed
	})
	if len(topUsers) > 5 {
		topUsers = topUsers[:5]
	}

	var expiringCerts int
	certWindow := now.Add(14 * 24 * time.Hour)
	for _, c := range certs {
		if c.NotAfter != nil && c.NotAfter.Before(certWindow) {
			expiringCerts++
		}
	}

	granularity := "hour"
	if win.ByDay {
		granularity = "day"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{
			"total_nodes":         len(nodes),
			"online_nodes":        onlineNodes,
			"expiring_soon_nodes": expiringSoonNodes,
			"total_users":         len(users),
			"active_users":        activeUsers,
			"expiring_soon_users": expiringSoonUsers,
			"total_certs":         len(certs),
			"expiring_certs":      expiringCerts,
			"active_connections":  totalConnections,
			"up_rate":             totalUpRate,
			"down_rate":           totalDownRate,
			"total_traffic":       totalNodeTraffic,
		},
		"range":               win.RangeKey,
		"start":               win.StartDate,
		"end":                 win.EndDate,
		"timezone":            win.TimezoneName,
		"granularity":         granularity,
		"nodes":               nodes,
		"top_users":           topUsers,
		"traffic_series":      series,
		"node_traffic_series": nodeTrafficSeries,
		"user_traffic_series": userTrafficSeries,
		"node_traffic":        nodeTraffic,
		"user_traffic":        userTraffic,
		"protocol_traffic":    protocolTraffic,
	})
}

func (s *Server) handleDashboardTrafficSeries(w http.ResponseWriter, r *http.Request) {
	win, err := s.parseDashboardWindow(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dimension := strings.TrimSpace(r.URL.Query().Get("dimension"))
	if dimension != "node" && dimension != "user" && dimension != "user_node" {
		writeError(w, http.StatusBadRequest, "invalid dimension")
		return
	}
	var ids []int64
	if rawIDs := strings.TrimSpace(r.URL.Query().Get("ids")); rawIDs != "" {
		for part := range strings.SplitSeq(rawIDs, ",") {
			if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
				ids = append(ids, id)
			}
		}
	}
	var userID, nodeID int64
	if rawUID := strings.TrimSpace(r.URL.Query().Get("user_id")); rawUID != "" {
		if id, err := strconv.ParseInt(rawUID, 10, 64); err == nil && id > 0 {
			userID = id
		}
	}
	if rawNID := strings.TrimSpace(r.URL.Query().Get("node_id")); rawNID != "" {
		if id, err := strconv.ParseInt(rawNID, 10, 64); err == nil && id > 0 {
			nodeID = id
		}
	}

	baseSeries, err := s.store.QueryTrafficSeries(win)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	buckets := make([]string, len(baseSeries))
	for i, pt := range baseSeries {
		buckets[i] = pt.Bucket
	}

	var entitySeries []model.EntityTrafficSeries
	switch dimension {
	case "user":
		entitySeries, err = s.store.QueryUserTrafficSeries(win, buckets, ids, 5)
	case "user_node":
		entitySeries, err = s.store.QueryUserNodeTrafficSeries(win, buckets, userID, nodeID, ids, 5)
	default:
		entitySeries, err = s.store.QueryNodeTrafficSeries(win, buckets, ids, 5)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	granularity := "hour"
	if win.ByDay {
		granularity = "day"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"range":       win.RangeKey,
		"start":       win.StartDate,
		"end":         win.EndDate,
		"timezone":    win.TimezoneName,
		"granularity": granularity,
		"dimension":   dimension,
		"series":      entitySeries,
	})
}

func (s *Server) handleDashboardTrafficBreakdown(w http.ResponseWriter, r *http.Request) {
	win, err := s.parseDashboardWindow(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	q := r.URL.Query()
	nodeFilter := db.NormalizeNodeFilter(q.Get("node_filter"))
	var nodeID, userID int64
	if raw := strings.TrimSpace(q.Get("node_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			nodeID = id
		}
	}
	if raw := strings.TrimSpace(q.Get("user_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			userID = id
		}
	}
	breakdown, err := s.store.QueryTrafficBreakdownFiltered(win, nodeFilter, nodeID, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range breakdown.Nodes {
		if !breakdown.Nodes[i].Deleted {
			breakdown.Nodes[i].Online = s.ws.IsNodeOnline(breakdown.Nodes[i].NodeID)
		}
	}
	writeJSON(w, http.StatusOK, breakdown)
}

func (s *Server) handleDashboardTrafficDomains(w http.ResponseWriter, r *http.Request) {
	win, err := s.parseDashboardWindow(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	q := r.URL.Query()
	nodeFilter := db.NormalizeNodeFilter(q.Get("node_filter"))
	var nodeID, userID int64
	if raw := strings.TrimSpace(q.Get("node_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			nodeID = id
		}
	}
	if raw := strings.TrimSpace(q.Get("user_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			userID = id
		}
	}
	limit := 200
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	search := strings.TrimSpace(q.Get("search"))

	report, err := s.store.QueryDomainTraffic(win, nodeFilter, nodeID, userID, search, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}
