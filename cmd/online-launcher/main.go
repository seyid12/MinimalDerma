package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// defaultURL is injected at build time via -ldflags="-X main.defaultURL=https://..."
var defaultURL = ""

func main() {
	urlFlag := flag.String("url", "", "Açılacak online Salon Takip adresi")
	flag.Parse()

	target := resolveTargetURL(*urlFlag)
	if target == "" {
		fmt.Fprintln(os.Stderr, "Online adres tanımlı değil. Yanına salon_url.txt ekleyin veya -url parametresi verin.")
		os.Exit(1)
	}
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		target = "https://" + target
	}

	openOnlineAppWindow(target)
}

func resolveTargetURL(flagVal string) string {
	if v := strings.TrimSpace(flagVal); v != "" {
		return v
	}
	if exe, err := os.Executable(); err == nil {
		cfgPath := filepath.Join(filepath.Dir(exe), "salon_url.txt")
		if raw, err := os.ReadFile(cfgPath); err == nil {
			if v := strings.TrimSpace(string(raw)); v != "" {
				return v
			}
		}
	}
	return strings.TrimSpace(defaultURL)
}

func openOnlineAppWindow(url string) {
	switch runtime.GOOS {
	case "windows":
		candidates := []string{
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
		}
		for _, bin := range candidates {
			if bin == "" {
				continue
			}
			if _, err := os.Stat(bin); err == nil {
				if err := exec.Command(bin, "--app="+url, "--window-size=1280,820").Start(); err == nil {
					return
				}
			}
		}
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()

	case "darwin":
		chrome := "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
		if _, err := os.Stat(chrome); err == nil {
			if err := exec.Command(chrome, "--app="+url).Start(); err == nil {
				return
			}
		}
		_ = exec.Command("open", url).Start()

	default:
		for _, bin := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
			if path, err := exec.LookPath(bin); err == nil {
				if err := exec.Command(path, "--app="+url).Start(); err == nil {
					return
				}
			}
		}
		_ = exec.Command("xdg-open", url).Start()
	}
}
