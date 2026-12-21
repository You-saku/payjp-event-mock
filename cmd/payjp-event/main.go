// payjp-event は PAY.JP の Webhook イベントをモックで任意の URL に送る CLI。
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"

	"github.com/You-saku/payjp-event-mock-server/internal/event"
	"github.com/You-saku/payjp-event-mock-server/internal/gui"
)

func main() {
	if err := root().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func root() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "payjp-event",
		Short: "PAY.JP の Webhook イベントをモックで任意の URL に送る",
		Long: `PAY.JP の Webhook イベントをモックで任意の URL に送る。

イベントは同梱テンプレ (docs.pay.jp の各オブジェクト例ベース) から作る。
テンプレには <ch_ID> <AMOUNT> のような placeholder があり、すべて埋めないと送信できない。
意味のある値は --set NAME=value で指定し、残りは --fill でダミー値にする。

送信先と token は環境変数 PAYJP_WEBHOOK_URL / PAYJP_WEBHOOK_TOKEN、またはカレントディレクトリの .env に書ける。`,
		Version:       version(),
		SilenceUsage:  true, // 実行時エラーで usage を出さない
		SilenceErrors: true, // エラー表示は main で 1 回だけ
	}
	cmd.AddCommand(listCmd(), showCmd(), sendCmd(), guiCmd())
	return cmd
}

func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		return bi.Main.Version
	}
	return "unknown"
}

func listCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "イベント種別の一覧 (種別<TAB>説明)",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			for _, t := range event.Templates {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", t.Type, t.Description)
			}
		},
	}
}

// buildOpts は show と send で共通の、イベント本文を組み立てるオプション。
type buildOpts struct {
	sets []string
	fill bool
}

func (o *buildOpts) register(cmd *cobra.Command) {
	cmd.Flags().StringArrayVar(&o.sets, "set", nil, "placeholder <NAME> を置換する NAME=value (複数指定可)。使える NAME は show の出力にある <...>")
	cmd.Flags().BoolVar(&o.fill, "fill", false, "残りの placeholder をダミー値で埋める")
	cmd.Args = cobra.ExactArgs(1)
	cmd.ValidArgsFunction = func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		var types []string
		for _, t := range event.Templates {
			types = append(types, t.Type+"\t"+t.Description)
		}
		return types, cobra.ShellCompDirectiveDefault
	}
}

// build は引数 (イベント種別 / JSON ファイル / "-" で標準入力) から本文を作り、--set と --fill を適用する。
func (o *buildOpts) build(arg string, stdin io.Reader) (string, error) {
	var text string
	if t, ok := event.Find(arg); ok {
		text = t.JSON()
	} else {
		var b []byte
		var err error
		if arg == "-" {
			b, err = io.ReadAll(stdin)
		} else if b, err = os.ReadFile(arg); errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("%q はイベント種別でもファイルでもありません (種別は payjp-event list で確認)", arg)
		}
		if err != nil {
			return "", err
		}
		text = strings.TrimSpace(string(b))
	}
	for _, kv := range o.sets {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || name == "" {
			return "", fmt.Errorf("--set は NAME=value 形式で指定してください: %q", kv)
		}
		var err error
		if text, err = event.Set(text, name, value); err != nil {
			return "", err
		}
	}
	if o.fill {
		text = event.Fill(text)
	}
	return text, nil
}

const sourceHelp = `<event> はイベント種別 (payjp-event list)、JSON ファイルのパス、または - (標準入力) のいずれか。
placeholder 以外の値を変えたい場合は show の出力を編集してファイルか標準入力で渡す。`

const (
	envURL   = "PAYJP_WEBHOOK_URL"
	envToken = "PAYJP_WEBHOOK_TOKEN"
)

// setting は送信先などの設定値を フラグ > 環境変数 > ./.env の優先順で決める。
func setting(flagValue, flagName, key string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if v := os.Getenv(key); v != "" {
		return v, nil
	}
	env, err := godotenv.Read(".env")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf(".env を読めません: %w", err)
	}
	if v := env[key]; v != "" {
		return v, nil
	}
	return "", fmt.Errorf("%s が未指定です (環境変数か ./.env に書くか、--%s で指定)", key, flagName)
}

func showCmd() *cobra.Command {
	var o buildOpts
	cmd := &cobra.Command{
		Use:   "show <event>",
		Short: "送信される JSON を表示する (送信しない)",
		Long: "送信される JSON を表示する (送信しない)。\n" +
			"placeholder は \"<ch_ID>\" \"<AMOUNT>\" のように文字列で残る。出力は常に正しい JSON なので jq に渡せる。\n\n" + sourceHelp,
		Example: `  payjp-event show charge.succeeded
  payjp-event show charge.succeeded --set ch_ID=ch_abc --fill`,
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := o.build(args[0], cmd.InOrStdin())
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), text)
			return nil
		},
	}
	o.register(cmd)
	return cmd
}

func sendCmd() *cobra.Command {
	var o buildOpts
	var url, token string
	cmd := &cobra.Command{
		Use:   "send <event>",
		Short: "イベントを Webhook URL に送信する",
		Long: "イベントを Webhook URL に POST し、相手の status と body を表示する。\n" +
			"placeholder が残っている場合は送信せずエラーにする。2xx 以外は終了コード 1。\n\n" +
			"送信先と token は フラグ > 環境変数 > ./.env の優先順で決まる:\n" +
			"  " + envURL + "    送信先の Webhook URL\n" +
			"  " + envToken + "  X-Payjp-Webhook-Token ヘッダーの値\n\n" + sourceHelp,
		Example: `  # 意味のある値だけ指定して、残りはダミー
  payjp-event send charge.succeeded --set ch_ID=ch_abc --set AMOUNT=500 --fill

  # placeholder 以外の値も変える
  payjp-event show charge.succeeded --fill | jq '.data.captured = false' | payjp-event send -

  # 送信先を一時的に変える
  payjp-event send charge.succeeded --fill --url http://localhost:3000/webhook`,
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := o.build(args[0], cmd.InOrStdin())
			if err != nil {
				return err
			}
			if err := event.Validate(text); err != nil {
				return err
			}
			url, err := setting(url, "url", envURL)
			if err != nil {
				return err
			}
			token, err := setting(token, "token", envToken)
			if err != nil {
				return err
			}
			status, body, err := event.Send(cmd.Context(), url, token, text)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "HTTP %d\n%s\n", status, body)
			if status < 200 || status > 299 {
				return fmt.Errorf("webhook が HTTP %d を返しました", status)
			}
			return nil
		},
	}
	o.register(cmd)
	cmd.Flags().StringVar(&url, "url", "", "送信先の Webhook URL ("+envURL+" より優先)")
	cmd.Flags().StringVar(&token, "token", "", "X-Payjp-Webhook-Token ヘッダーの値 ("+envToken+" より優先)")
	return cmd
}

func guiCmd() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:   "gui",
		Short: "ブラウザで編集・送信する GUI を起動する",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// 任意の URL に POST できるサーバーなので localhost にだけ公開する
			ln, err := net.Listen("tcp", net.JoinHostPort("localhost", strconv.Itoa(port)))
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "http://localhost:%d\n", port)
			return http.Serve(ln, gui.Handler())
		},
	}
	cmd.Flags().IntVar(&port, "port", 9999, "待ち受けるポート")
	return cmd
}
