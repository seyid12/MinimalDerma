package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// openAppWindow launches the local desktop web app in frameless Chrome/Edge app
// mode when available, falling back cleanly to the OS default browser.
func openAppWindow(url string) {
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
