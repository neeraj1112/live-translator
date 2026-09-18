// Starts a Cloudflare quick tunnel to the local server and prints ready-to-share links.
// Uses cloudflared from PATH or ./tools/cloudflared(.exe) (download from
// github.com/cloudflare/cloudflared/releases). The public URL changes on every start.
package main

import (
	"bufio"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func findCloudflared() string {
	name := "cloudflared"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, p := range []string{filepath.Join("tools", name), filepath.Join("..", "tools", name)} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("cloudflared"); err == nil {
		return p
	}
	return ""
}

func main() {
	target := env("TUNNEL_TARGET", "http://localhost:3040")
	outFile := env("TUNNEL_URL_FILE", "tunnel-url.txt")
	bin := findCloudflared()
	if bin == "" {
		fmt.Fprintln(os.Stderr, "cloudflared not found: put it in ./tools/ or on PATH (github.com/cloudflare/cloudflared/releases)")
		os.Exit(1)
	}
	room := fmt.Sprintf("tc-%04x", rand.New(rand.NewSource(time.Now().UnixNano())).Intn(0xffff))

	cmd := exec.Command(bin, "tunnel", "--url", target, "--no-autoupdate")
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "could not start %s: %v\n", bin, err)
		os.Exit(1)
	}

	// Ctrl+C stops cloudflared too.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		<-sig
		_ = cmd.Process.Kill()
	}()

	re := regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)
	var once sync.Once
	scan := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			line := sc.Text()
			fmt.Fprintln(os.Stderr, line)
			if m := re.FindString(line); m != "" {
				once.Do(func() { go announce(m, room, outFile) })
			}
		}
	}
	go scan(stdout)
	go scan(stderr)

	err := cmd.Wait()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = 1
		}
	}
	fmt.Printf("cloudflared exited with code %d\n", code)
	os.Exit(code)
}

// announce waits a few seconds before anyone touches the hostname: a DNS lookup before the
// record has propagated makes resolvers cache "non-existent" for up to 30 minutes.
func announce(url, room, outFile string) {
	time.Sleep(5 * time.Second)
	_ = os.WriteFile(outFile, []byte(url), 0o644)
	fmt.Println()
	fmt.Println("==================================================================")
	fmt.Printf("PUBLIC URL : %s\n", url)
	fmt.Printf("client     : %s/?room=%s&name=Client&lang=ko&partner=hi&autojoin=1\n", url, room)
	fmt.Printf("you        : http://localhost:3040/?room=%s&name=Me&lang=hi&partner=ko\n", room)
	fmt.Println("              (same room; use localhost for yourself, the public URL is for the other side)")
	fmt.Println("Wait ~10 s before the first visit so DNS has propagated. Stop with Ctrl+C after the call.")
	fmt.Println("The URL changes on every start. No login: keep the room name private.")
	fmt.Println("==================================================================")
	fmt.Println()
}
