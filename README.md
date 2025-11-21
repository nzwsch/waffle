# waffle

## ✅ 使い方

### Flatpak で起動したいとき

```bash
go run main.go --use-flatpak
```

→ `flatpak run io.github.xyproto.zsnes` を実行する

### ネイティブバイナリを手動指定したいとき

```bash
go run main.go --zsnes-path=/opt/zsnes/zsnes
```

### デフォルト（/usr/bin/zsnes）

```bash
go run main.go
```
