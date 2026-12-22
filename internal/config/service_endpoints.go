package config

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// ServiceEndpoint 是采集端视角下 applog 服务端点的目标 IP 与端口。
// 开启“服务端点流量过滤”后，采集端会排除所有目的为这些端点的会话。
type ServiceEndpoint struct {
	IP   string
	Port int
}

// String 返回用于日志的 ip:port 形式。
func (e ServiceEndpoint) String() string {
	return net.JoinHostPort(e.IP, strconv.Itoa(e.Port))
}

// parseServiceEndpoints 解析逗号分隔的 ip:port 列表，拒绝主机名和非法端口。
// 这里的 IP 是采集端看到的 applog 服务地址，不是容器内网地址。
func parseServiceEndpoints(raw string) ([]ServiceEndpoint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	seen := make(map[string]struct{})
	out := make([]ServiceEndpoint, 0)
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		host, portText, err := net.SplitHostPort(item)
		if err != nil {
			return nil, fmt.Errorf("APPLOG_SERVICE_ENDPOINTS 条目 %q 非法（需为 ip:port，多个用逗号分隔）", item)
		}
		ip := net.ParseIP(strings.TrimSpace(host))
		if ip == nil {
			return nil, fmt.Errorf("APPLOG_SERVICE_ENDPOINTS 条目 %q 的主机必须是 IP 地址", item)
		}
		port, err := strconv.Atoi(portText)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("APPLOG_SERVICE_ENDPOINTS 条目 %q 的端口需在 1..65535", item)
		}
		key := net.JoinHostPort(ip.String(), strconv.Itoa(port))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, ServiceEndpoint{IP: ip.String(), Port: port})
	}
	return out, nil
}
