package helpers

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

var stdin = bufio.NewReader(os.Stdin)

// EnvOrAsk returns the environment variable key, or asks in the terminal until something is typed.
func EnvOrAsk(key, question string) (string, error) {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value, nil
	}
	answer, err := Ask(question)
	if err != nil {
		return "", fmt.Errorf("no answer given; run in a terminal or set %s: %w", key, err)
	}
	return answer, nil
}

// Ask repeats the question in the terminal until something is typed.
func Ask(question string) (string, error) {
	for {
		fmt.Print(question)
		line, err := stdin.ReadString('\n')
		if value := strings.TrimSpace(line); value != "" {
			return value, nil
		}
		if err != nil {
			fmt.Println()
			return "", err
		}
	}
}

func ClearScreen() {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "cls")
	} else {
		cmd = exec.Command("clear")
	}
	cmd.Stdout = os.Stdout
	cmd.Run()
}

func EnvOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
