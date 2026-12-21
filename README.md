# payjp-event-mock-server

PAY.JP の Webhook イベントをモックで任意の URL に送る CLI (`payjp-event`)。ブラウザで編集して送る GUI も同じバイナリに入っている。

## インストール

```
go install github.com/You-saku/payjp-event-mock-server/cmd/payjp-event@latest
```

clone してローカルで使う場合 (要 Go):

```
git clone https://github.com/You-saku/payjp-event-mock-server.git
cd payjp-event-mock-server
cp .env.example .env              # 送信先と token を埋める
go build ./cmd/payjp-event        # ./payjp-event が利用可能
./payjp-event list
```

## 使い方

```
payjp-event list                  イベント種別の一覧
payjp-event show <event>          送信される JSON を表示 (送信しない)
payjp-event send <event>          Webhook URL に送信
payjp-event gui [--port 9999]     GUI を起動 (localhost のみ)
```

`<event>` はイベント種別、JSON ファイルのパス、`-` (標準入力) のいずれか。詳細は `payjp-event <command> --help`。

送信先と token はカレントディレクトリの `.env` (git 管理外) か環境変数に書く。`.env.example` をコピーして使う。優先順は `--url` / `--token` フラグ > 環境変数 > `.env`。

```
PAYJP_WEBHOOK_URL=http://localhost:3000/webhook
PAYJP_WEBHOOK_TOKEN=whook_xxx
```

イベントは同梱テンプレから作る。テンプレには `<ch_ID>` `<AMOUNT>` のような placeholder があり、残ったままだと送信されず、残っている名前と行が一覧で出る。`show` の出力は placeholder が残っていても正しい JSON (`"amount": "<AMOUNT>"`) なので、そのまま `jq` に渡せる。`show` / `send` 共通で次のオプションで埋める。

- `--set NAME=value` : placeholder `<NAME>` を置換 (複数可)。同名の placeholder はすべて同じ値になる。数値の項目は数値になる。存在しない名前を指定すると、使える名前がエラーに出る
- `--fill` : 残りをダミー値で埋める

```
# 意味のある値だけ指定して、残りはダミー
payjp-event send charge.succeeded --set ch_ID=ch_abc --set AMOUNT=500 --fill

# placeholder 以外の値も変える
payjp-event show charge.succeeded --fill | jq '.data.captured = false' | payjp-event send -
```

`send` は相手の status と body を出力する。2xx 以外や送信失敗は終了コード 1。

## 構成

- `cmd/payjp-event` : CLI ([cobra](https://github.com/spf13/cobra))。`.env` の読み込みは [godotenv](https://github.com/joho/godotenv)
- `internal/event` : テンプレ展開・placeholder 置換・検証・送信。CLI と GUI の共通実装
- `internal/event/templates.json` : イベントテンプレ (docs.pay.jp の各オブジェクト例ベース)。バイナリに埋め込むので編集後は再ビルド
- `internal/gui` : GUI のページと、`internal/event` を呼ぶだけの HTTP API

```
go test ./...
```
