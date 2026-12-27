---
title: "Zero-Configuration Trusted HTTPS with minikube"
linkTitle: "Trusted HTTPS Setup"
weight: 1
---

## Overview

minikube provides zero-configuration, user-level trusted HTTPS access for services running in your local cluster without requiring root privileges or persisting a CA private key on disk.

When starting minikube with the `--https` flag:

1. **In-Memory Root CA**: minikube generates a per-profile Certificate Authority (`minikube-<profile>`) in memory, signs a cluster TLS certificate valid for the cluster IP, `127.0.0.1`, `localhost`, and `*.<profile>.minikube.internal`, and immediately discards the CA private key.
2. **User-Level Trust Store**: The public CA certificate is installed into your user-level trust store without root privileges:
   - **macOS**: Login Keychain (`~/Library/Keychains/login.keychain-db`)
   - **Linux**: NSS user database (`~/.pki/nssdb`, trust flags `C,,`) and detected Firefox profiles (native, Snap, and Flatpak)
   - **Windows**: Current User Root certificate store
3. **Cluster TLS Secret**: The signed certificate and key are stored as a Kubernetes TLS Secret (`kube-system/minikube-tls`) and persisted in `~/.minikube/profiles/<profile>/`.
4. **Ingress Default Certificate**: When the `traefik` (or `ingress`) addon is enabled on a cluster started with `--https`, it is automatically configured to serve `minikube-tls` as its default certificate.

---

## Prerequisites

- **macOS / Windows**: No extra tools required (uses built-in `security` / `certutil.exe`).
- **Linux**: Requires `certutil` to register the CA in browser NSS trust stores:
  - Debian/Ubuntu: `sudo apt install libnss3-tools`
  - Fedora/RHEL: `sudo dnf install nss-tools`
  - Arch Linux: `sudo pacman -S nss`

## Walkthrough

### Step 1: Start minikube with `--https`

```shell
minikube start --https
```

Example output:
```text
* Installed trusted CA minikube-minikube in the user trust store
* Installed TLS certificate for 192.168.64.3 in the cluster
```

On macOS and Windows, the first start triggers a one-time user confirmation (Touch ID / password / confirmation dialog). Subsequent starts reuse the existing CA and certificate without prompting again unless the cluster IP changes or the certificate is nearing expiration.

> **Note:** On Linux, Chrome/Chromium caches `~/.pki/nssdb` while running. Restart the browser once after the first `minikube start --https` if it was already open.

### Step 2: Enable the Traefik addon

```shell
minikube addons enable traefik
```

Because the cluster was started with `--https`, minikube configures Traefik's default `TLSStore` to use `kube-system/minikube-tls` automatically.

### Step 3: Deploy an example app and Ingress

```shell
cat <<'EOF' | kubectl apply -f -
apiVersion: v1
kind: Namespace
metadata:
  name: https-example
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: app
  namespace: https-example
spec:
  replicas: 1
  selector:
    matchLabels:
      app: echo
  template:
    metadata:
      labels:
        app: echo
    spec:
      containers:
      - name: echo-server
        image: kicbase/echo-server:1.0
        ports:
        - containerPort: 8080
---
apiVersion: v1
kind: Service
metadata:
  name: app
  namespace: https-example
spec:
  ports:
  - port: 8080
    targetPort: 8080
  selector:
    app: echo
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: app
  namespace: https-example
spec:
  ingressClassName: traefik
  rules:
  - http:
      paths:
      - path: /app
        pathType: Prefix
        backend:
          service:
            name: app
            port:
              number: 8080
  - host: app.minikube.minikube.internal
    http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: app
            port:
              number: 8080
EOF
```

### Step 4: Verify trusted HTTPS access

Open `https://<minikube-ip>/app` in your browser (using the IP from `minikube ip`) — it connects over HTTPS without certificate warnings.

To test host-based routing with the wildcard SAN (`*.<profile>.minikube.internal`), map the hostname in `/etc/hosts`:

```shell
echo "$(minikube ip) app.minikube.minikube.internal" | sudo tee -a /etc/hosts
```

Then open `https://app.minikube.minikube.internal` in your browser.

#### Testing with `curl`

On Linux, CLI tools like `curl` do not read the user NSS database (`~/.pki/nssdb`). Pass the profile's CA certificate explicitly with `--cacert`:

```shell
curl --cacert ~/.minikube/profiles/minikube/ingress-ca.crt "https://$(minikube ip)/app"
```

### Step 5: Cleaning up

Deleting the profile automatically removes the `minikube-<profile>` CA certificate from your user trust store:

```shell
minikube delete
```
