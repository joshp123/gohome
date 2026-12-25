package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joshp123/gohome/internal/config"
	"github.com/joshp123/gohome/plugins/roborock"
)

func roborockMain(args []string) {
	if len(args) == 0 {
		roborockUsage()
		os.Exit(2)
	}

	switch args[0] {
	case "bootstrap":
		roborockBootstrapCmd(args[1:])
	case "probe":
		roborockProbeCmd(args[1:])
	default:
		roborockUsage()
		os.Exit(2)
	}
}

func roborockUsage() {
	fmt.Println("gohome roborock <command> [args]")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Println("  bootstrap --email user@example.com [--config path] [--bootstrap-file path]")
	fmt.Println("  probe --methods get_timer,get_status [--device-id id] [--config path]")
}

func roborockBootstrapCmd(args []string) {
	flags := flag.NewFlagSet("roborock bootstrap", flag.ExitOnError)
	email := flags.String("email", "", "Roborock account email")
	configPath := flags.String("config", config.DefaultPath, "Path to config.pbtxt")
	bootstrapFile := flags.String("bootstrap-file", "", "Override bootstrap file path")
	_ = flags.Parse(args)

	if *email == "" {
		fatal("roborock bootstrap", fmt.Errorf("--email is required"))
	}

	path := *bootstrapFile
	if path == "" {
		cfg, err := config.Load(*configPath)
		if err != nil {
			fatal("roborock bootstrap", err)
		}
		path = cfg.GetRoborock().GetBootstrapFile()
		if path == "" {
			fatal("roborock bootstrap", fmt.Errorf("roborock.bootstrap_file is required in config or via --bootstrap-file"))
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	client := roborock.NewRoborockApiClient(*email, "")
	if err := client.RequestCodeV4(ctx); err != nil {
		fatal("roborock bootstrap", err)
	}
	fmt.Println("Verification code sent. Check your email.")

	fmt.Print("Enter code: ")
	text, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	code := strings.TrimSpace(text)
	if code == "" {
		fatal("roborock bootstrap", fmt.Errorf("code is required"))
	}

	// The wait for the email does not count against the login.
	ctx, cancel = context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	userData, err := client.CodeLoginV4(ctx, code)
	if err != nil {
		var olderLoginErr error
		userData, olderLoginErr = client.CodeLogin(ctx, code)
		if olderLoginErr != nil {
			fatal("roborock bootstrap", errors.Join(err, olderLoginErr))
		}
	}

	baseURL, err := client.BaseURL(ctx)
	if err != nil {
		fatal("roborock bootstrap", err)
	}

	payload := roborock.BootstrapState{
		SchemaVersion: 1,
		Username:      *email,
		BaseURL:       baseURL,
	}
	payload.UserData, err = json.Marshal(userData)
	if err != nil {
		fatal("roborock bootstrap", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fatal("roborock bootstrap", err)
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		fatal("roborock bootstrap", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		fatal("roborock bootstrap", err)
	}

	fmt.Printf("Wrote Roborock bootstrap to %s\n", path)
}

// roborockProbeCmd prints the vacuum's raw answers to read methods the gRPC service does not cover.
func roborockProbeCmd(args []string) {
	flags := flag.NewFlagSet("roborock probe", flag.ExitOnError)
	deviceID := flags.String("device-id", "", "Roborock device id (needed only with more than one device)")
	configPath := flags.String("config", config.DefaultPath, "Path to config.pbtxt")
	methods := flags.String("methods", "", "Comma-separated read methods, each starting with get_ or app_get_")
	_ = flags.Parse(args)
	if *methods == "" {
		roborockUsage()
		os.Exit(2)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fatal("roborock probe", err)
	}
	roborockCfg, err := roborock.ConfigFromProto(cfg.Roborock)
	if err != nil {
		fatal("roborock probe", err)
	}
	client, err := roborock.NewClient(roborockCfg)
	if err != nil {
		fatal("roborock probe", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if *deviceID == "" {
		devices, err := client.Devices(ctx)
		if err != nil {
			fatal("roborock probe", err)
		}
		if len(devices) != 1 {
			fatal("roborock probe", fmt.Errorf("found %d devices; pass --device-id", len(devices)))
		}
		*deviceID = devices[0].ID
	}
	for _, method := range strings.Split(*methods, ",") {
		answer, err := client.RawRead(ctx, *deviceID, strings.TrimSpace(method))
		if err != nil {
			fmt.Printf("%s: error: %v\n", method, err)
			continue
		}
		data, err := json.MarshalIndent(answer, "", "  ")
		if err != nil {
			fatal("roborock probe", err)
		}
		fmt.Printf("%s:\n%s\n", method, data)
	}
}
