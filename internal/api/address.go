package api

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"savehub/internal/desktop"
)

// lanIPs lists this machine's private IPv4 addresses, the one with the
// default route first ("" entries skipped).
func lanIPs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(ip net.IP) {
		if ip == nil || ip.To4() == nil || !ip.IsPrivate() || seen[ip.String()] {
			return
		}
		seen[ip.String()] = true
		out = append(out, ip.String())
	}
	// Dialing UDP sends nothing; it only picks the outgoing interface.
	if c, err := net.Dial("udp", "192.0.2.1:9"); err == nil {
		add(c.LocalAddr().(*net.UDPAddr).IP)
		c.Close()
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		name := strings.ToLower(i.Name)
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 ||
			strings.Contains(name, "vethernet") || strings.Contains(name, "docker") || strings.Contains(name, "virtualbox") ||
			strings.Contains(name, "vmware") || strings.Contains(name, "wsl") || strings.HasPrefix(name, "br-") || strings.HasPrefix(name, "veth") {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				add(n.IP)
			}
		}
	}
	return out
}

// address tells the UI how other devices reach SaveHub: this machine's LAN
// address and port. In Docker the browser's own address is the better answer
// (the container's IP isn't reachable), which the UI prefers when it isn't localhost.
func (s *Server) address(w http.ResponseWriter, r *http.Request) {
	port := s.e.Config().Port
	var ips []string
	if !inDocker() { // a container's own IPs aren't reachable from the LAN
		ips = lanIPs()
	}
	urls := make([]string, 0, len(ips))
	for _, ip := range ips {
		urls = append(urls, fmt.Sprintf("http://%s:%d", ip, port))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"port":    port,
		"urls":    urls,
		"desktop": os.Getenv("SAVEHUB_SETTINGS") != "", // run by the Windows app: the port can be changed here
		"docker":  inDocker(),
	})
}

func inDocker() bool {
	_, err := os.Stat("/.dockerenv")
	return err == nil
}

// setPort changes the port of the Windows app's SaveHub, then restarts the
// server (the tray app starts it again on the new port).
func (s *Server) setPort(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("SAVEHUB_SETTINGS") == "" {
		writeErr(w, http.StatusBadRequest, errors.New("the port is set by how SaveHub is run (for Docker: the ports mapping in docker-compose.yml)"))
		return
	}
	var req struct {
		Port int `json:"port"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Port < 1024 || req.Port > 65535 {
		writeErr(w, http.StatusBadRequest, errors.New("choose a port between 1024 and 65535"))
		return
	}
	if req.Port != s.e.Config().Port {
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", req.Port))
		if err != nil {
			writeErr(w, http.StatusConflict, fmt.Errorf("port %d is already in use by another program", req.Port))
			return
		}
		l.Close()
	}
	st, err := desktop.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	st.Port = req.Port
	if err := st.Save(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"port": req.Port, "restarting": true})
	go func() {
		time.Sleep(500 * time.Millisecond)
		s.log.Info("port changed; restarting", "port", req.Port)
		os.Exit(0)
	}()
}
