# SuperWiFi Releases

Public installer and binary releases for **SuperWiFi** on OpenWrt routers (`arm64`, `armv7`, `x86_64`).

## Install on OpenWrt

```sh
wget -O- https://raw.githubusercontent.com/Samiul286/SupurWiFi/main/install.sh | sh
```

## Update existing installation (keeps data)

```sh
wget -O /tmp/sw.tar.gz https://github.com/Samiul286/SupurWiFi/releases/latest/download/superwifi-linux-arm64.tar.gz && /etc/init.d/superwifi stop && tar -xzf /tmp/sw.tar.gz -C /tmp && cp /tmp/superwifi/bin/superwifid /usr/sbin/superwifid && chmod 0755 /usr/sbin/superwifid && ln -sf superwifid /usr/sbin/sw && /etc/init.d/superwifi start
```

## Uninstall

Keep data in `/etc/bago`:
```sh
wget -O- https://raw.githubusercontent.com/Samiul286/SupurWiFi/main/install.sh | sh -s -- --uninstall
```

Remove everything including data:
```sh
wget -O- https://raw.githubusercontent.com/Samiul286/SupurWiFi/main/install.sh | sh -s -- --uninstall --purge
```

## Releases

Download compiled archives and `SHA256SUMS` from [Releases](https://github.com/Samiul286/SupurWiFi/releases).
