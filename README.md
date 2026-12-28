# zero

Direct-download (free-upload) link builder panel. Own clean-room code,
no license system.

The only feature: paste a VLESS XHTTP link (or subscription text),
give the Iran address, foreign address and tunnel port, and get two
links — direct download (upload via Iran, download direct from the
foreign server via Xray `downloadSettings`) and a fallback link
(everything via Iran).

## Run

```
zero init [--listen 0.0.0.0:7788] [--password PW]
zero serve [--config /etc/zero/config.json]
zero passwd [PW]
zero version
```

Panel: `http://<server-ip>:7788` — login, then the direct-download form.
