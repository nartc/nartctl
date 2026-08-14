# Host SSH bootstrap runbook

This runbook establishes owner-administered SSH from M5 to an execution Host over
Tailscale. It records the verified Tower procedure and provides the same checklist
for M2.

The resulting contract is:

- the short Tailscale machine name works with ordinary `ssh` and `scp`;
- M5 selects the Host's actual operating-system account automatically;
- the SSH server host key is verified out of band before first trust;
- authentication uses a dedicated Ed25519 key held by the 1Password SSH agent;
- only the public key and its fingerprint are written to disk;
- noninteractive `BatchMode` authentication succeeds without a Host password.

Never record a Host password, a 1Password private key, an auth key, or other
credential in this repository.

When entering a multi-command checkpoint through an interactive SSH session, do
not run `set -euo pipefail` directly in that interactive shell. In particular,
`set -u` can terminate a customized prompt that reads an unset variable. If a
checkpoint needs fail-fast behavior, contain it in a parenthesized subshell so a
failure returns to the SSH prompt.

## Tower record

| Field | Verified value |
| --- | --- |
| M5 SSH alias | `tower` |
| Tailscale machine name | `tower` |
| Tailscale FQDN | `tower.tail51915a.ts.net` |
| Tailscale IPv4 | `100.78.55.86` |
| Tailscale IPv6 | `fd7a:115c:a1e0::693b:3757` |
| Tailscale stable node ID | `ntj8rNnjLK11CNTRL` |
| Tailscale version at enrollment inventory | `1.102.1` |
| Host operating-system account | `nartctower` |
| Host operating-system hostname | `nartctowerssh` |
| Operating system | Fedora Linux 44 Workstation |
| Architecture | `x86_64` / release architecture `linux_amd64` |
| Logical CPUs available to Fedora | 6 |
| Installed memory | 15 GiB reported by `free` |
| Available memory at capacity inventory | 14 GiB |
| Swap | 8 GiB zram, unused at capacity inventory |
| Motherboard | ASUS PRIME Z370-A |
| Firmware | American Megatrends / ASUS BIOS 2801 |
| Administrative account groups | `nartctower`, `wheel` |
| `/opt` filesystem | Encrypted Btrfs root filesystem |
| `/var/lib` filesystem | Same encrypted Btrfs root filesystem as `/opt` |
| Available filesystem capacity at inventory | 193 GiB |
| Service manager | systemd 259 |
| SELinux | Enforcing |
| Passwordless sudo | No |
| SSH server host-key fingerprint | `SHA256:CuB6g6doWDAq+uhYuINMeav/sQoNM3s12423YMD5Jvc` |
| 1Password SSH Key item | `nartctl M5 to tower` |
| M5 public-key file | `~/.ssh/nartctl-tower.pub` |
| M5 administration-key fingerprint | `SHA256:M6+Kt+bH5pyaKSfarpffL1LnuHjC0TFq+PBr0t9oc8Y` |
| SSH transport | Regular OpenSSH over Tailscale |

Tower did not advertise a Tailscale SSH host key during setup. The
`tailscale ssh tower` command therefore failed strict host-key checking. The
working transport is the machine's regular OpenSSH server reached through its
authenticated Tailscale address.

At enrollment inventory, `tailscale status --json --peers=false` reported
`BackendState=Running`, local node ID `ntj8rNnjLK11CNTRL`, and `Online=true`.
The stable node ID is the enrollment credential binding; the friendly name,
operating-system hostname, and Tailscale addresses are recorded diagnostics but
are not substitutes for that identity.

## M5 Controller enrollment record

| Field | Verified value |
| --- | --- |
| Tailscale machine name | `m5` |
| Tailscale FQDN | `m5.tail51915a.ts.net` |
| Tailscale IPv4 | `100.74.237.107` |
| Tailscale IPv6 | `fd7a:115c:a1e0::df3b:ed6f` |
| Tailscale stable node ID | `nibEFqbuvF11CNTRL` |
| Tailscale version at enrollment inventory | `1.98.10` |
| Operating-system hostname | `nartc’s MacBook Pro` |
| Operating system | macOS |

At enrollment inventory, M5 also reported `BackendState=Running` and
`Online=true`. Tower's Host configuration pins this stable Controller node ID;
the Controller's Tower enrollment pins Tower's stable node ID.

## Procedure

Set these shell-independent values before following the procedure for another
Host:

```text
<alias>              Short name used with ssh, such as tower or m2
<tailscale-fqdn>      FQDN from the Tailscale Machines page
<tailscale-ipv4>      Stable 100.x Tailscale IPv4 address
<tailscale-ipv6>      Stable fd7a:115c:a1e0::/48 Tailscale IPv6 address
<tailscale-node-id>   Stable Tailscale node/device ID used for enrollment
<remote-user>         Operating-system login account on the Host
<host-fingerprint>    SHA-256 fingerprint verified on the Host console
<key-item-name>       Dedicated 1Password SSH Key item title
<public-key-file>     Public-only file under ~/.ssh on M5
<key-fingerprint>     SHA-256 fingerprint of the dedicated administration key
```

### 1. Prove MagicDNS and port 22 from M5

```sh
ping -c 1 <alias>
nc -vz -w 3 <alias> 22
```

The short name must resolve to the expected Tailscale FQDN and IPv4 address, and
TCP port 22 must accept a connection.

For Tower, the verified commands were:

```sh
ping -c 1 tower
nc -vz -w 3 tower 22
```

### 2. Capture but do not accept the first SSH host key

From M5:

```sh
ssh -o ConnectTimeout=10 <alias>
```

Stop at the authenticity prompt. Do not enter `yes` until the displayed
fingerprint has been verified from a trusted local console.

### 3. Verify the SSH server key on the physical Host

At the Host's physical or otherwise trusted console:

```sh
sudo ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256
```

Require an exact match with the fingerprint displayed on M5. Reconnect from M5
and enter the full verified fingerprint at the trust prompt.

### 4. Discover the Host login account and operating system

The Tailscale machine name, operating-system hostname, and operating-system user
are independent values. A prompt like `user@hostname` identifies the last two.

Connect once with the explicit operating-system account:

```sh
ssh <remote-user>@<alias>
```

Then record:

```sh
whoami
hostname
cat /etc/os-release
```

Tower's initial `ssh tower` attempted the M5 account name `nartc` and failed.
The successful explicit connection was `ssh nartctower@tower`.

### 5. Configure the stable M5 SSH alias

Create `~/.ssh` if necessary, then protect the directory and configuration:

```sh
mkdir -p ~/.ssh
chmod 700 ~/.ssh
nano ~/.ssh/config
chmod 600 ~/.ssh/config
```

Add a Host block. Tower uses:

```sshconfig
Host tower
    HostName tower.tail51915a.ts.net
    User nartctower
```

At this checkpoint, `ssh tower` must select the correct remote account, even if
it still asks for the Host password.

### 6. Confirm that OpenSSH uses the 1Password agent

On macOS, the effective configuration must point at the 1Password socket:

```sh
ssh -G <alias> | grep -E '^(hostname|user|identityagent|identitiesonly) '
```

The expected agent path is:

```text
~/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock
```

List the identities exposed by that specific agent:

```sh
SSH_AUTH_SOCK="$HOME/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock" ssh-add -l -E sha256
```

An empty result from an unqualified `ssh-add -l` does not prove the 1Password
agent is unavailable; that command may be inspecting a different default socket.

### 7. Create a dedicated Host administration key in 1Password

In the 1Password Mac app:

1. Open a Personal or Private vault.
2. Create a new **SSH Key** item.
3. Give it the planned `<key-item-name>`.
4. Select **Add Private Key**, then **Generate New Key**.
5. Choose Ed25519 and save the item.

Run the socket-specific `ssh-add -l -E sha256` command again and record the new
public fingerprint. The private key remains inside 1Password.

### 8. Save and verify only the public key on M5

Copy the **Public Key** field from the 1Password item. Do not copy the private
key. Save and inspect the public key:

```sh
pbpaste > <public-key-file>
chmod 644 <public-key-file>
ssh-keygen -lf <public-key-file> -E sha256
```

Require an exact match with `<key-fingerprint>`.

For Tower:

```sh
pbpaste > ~/.ssh/nartctl-tower.pub
chmod 644 ~/.ssh/nartctl-tower.pub
ssh-keygen -lf ~/.ssh/nartctl-tower.pub -E sha256
```

### 9. Pin the Host alias to the dedicated public key

Add `IdentityFile` and `IdentitiesOnly` to the Host block. OpenSSH uses the
public key to select the matching private key from the 1Password agent.

Tower's complete block is:

```sshconfig
Host tower
    HostName tower.tail51915a.ts.net
    User nartctower
    IdentityFile ~/.ssh/nartctl-tower.pub
    IdentitiesOnly yes
```

Keep the existing global or Host-specific `IdentityAgent` configuration that
points OpenSSH at 1Password.

### 10. Authorize the public key on the Host

Because a 1Password-managed key has no local private-key file, use
`ssh-copy-id`'s public-key-only mode:

```sh
ssh-copy-id -f -i <public-key-file> <alias>
```

Enter the Host account password for this one-time authorization. For Tower:

```sh
ssh-copy-id -f -i ~/.ssh/nartctl-tower.pub tower
```

Without `-f`, macOS `ssh-copy-id` strips the `.pub` suffix, looks for a local
private key, and fails. That missing private-key file is expected when the key is
managed by 1Password.

### 11. Prove key-only, noninteractive authentication

```sh
ssh -o BatchMode=yes <alias> \
  'whoami; hostname; ssh-keygen -lf ~/.ssh/authorized_keys -E sha256'
```

Approve the 1Password request if prompted. The command must not ask for the Host
password. Require the expected remote account, hostname, and administration-key
fingerprint.

Tower passed with:

```text
nartctower
nartctowerssh
256 SHA256:M6+Kt+bH5pyaKSfarpffL1LnuHjC0TFq+PBr0t9oc8Y no comment (ED25519)
```

## M2 checklist

Repeat the procedure with distinct values and a distinct 1Password SSH key:

- [ ] Confirm the M2 Tailscale machine name, FQDN, and IPv4 address.
- [ ] Record M2's Tailscale IPv6 address and stable node/device ID.
- [ ] Prove short-name MagicDNS and port 22 from M5.
- [ ] Enable macOS **Remote Login** on M2 if port 22 is not listening.
- [ ] Capture the first SSH host-key prompt without accepting it.
- [ ] Verify M2's Ed25519 host-key fingerprint at its physical console.
- [ ] Record the macOS login account and operating-system hostname.
- [ ] Add the `Host m2` alias to M5's SSH configuration.
- [ ] Create a dedicated `nartctl M5 to m2` Ed25519 key in 1Password.
- [ ] Save only its public key as `~/.ssh/nartctl-m2.pub`.
- [ ] Pin the M2 Host block with `IdentityFile` and `IdentitiesOnly yes`.
- [ ] Install the public key with `ssh-copy-id -f`.
- [ ] Prove `ssh -o BatchMode=yes m2 ...` without a Host password.

Do not assume M2's macOS account name matches its Tailscale machine name or its
operating-system hostname.

### M2 Tailscale access-control checkpoint

Nartctl uses two independent network directions during M2 enrollment:

1. M5 initiates regular OpenSSH connections to M2 on TCP `22` for setup,
   verified release installation, and owner administration.
2. M2 initiates the nartctl Host session to M5 on TCP `7443`.

This procedure uses ordinary OpenSSH over the Tailscale network. It does not
enable Tailscale SSH and does not require an entry in the policy's `ssh`
section. Tailscale grants permit the network connections; the verified OpenSSH
host key and dedicated 1Password key still authenticate M5 to M2, while the
nartctl enrollment record and LocalAPI `WhoIs` checks authenticate the Host and
Controller session.

Before changing the policy, collect M2's exact identity from M2:

```sh
tailscale status --json --peers=false |
  jq '{
    backendState: .BackendState,
    self: {
      id: .Self.ID,
      hostName: .Self.HostName,
      dnsName: .Self.DNSName,
      tailscaleIPs: .Self.TailscaleIPs,
      online: .Self.Online,
      os: .Self.OS
    }
  }'
```

Require `backendState` to be `Running`, `online` to be `true`, and `os` to be
`macOS`. Record the stable node ID separately from the IPv4 and IPv6 addresses.
The node ID is the nartctl enrollment credential; the addresses are selectors
for this access-control policy.

In the Tailscale admin console, open **Access controls** and append the following
two entries to the existing top-level `grants` array. Do not replace the Tower
grant or any unrelated reviewed rules. Substitute M2's recorded addresses for
the two placeholders:

```json
{
	"src": ["100.74.237.107", "fd7a:115c:a1e0::df3b:ed6f"],
	"dst": ["<m2-tailscale-ipv4>", "<m2-tailscale-ipv6>"],
	"ip": ["tcp:22"]
},
{
	"src": ["<m2-tailscale-ipv4>", "<m2-tailscale-ipv6>"],
	"dst": ["100.74.237.107", "fd7a:115c:a1e0::df3b:ed6f"],
	"ip": ["tcp:7443"]
}
```

These are intentionally separate grants because they authorize different
initiators, destinations, and services. Tailscale grants are additive: a narrow
rule does not override a broader existing rule. Review the rest of the policy
if the intended result is that M2 can reach no other M5 port.

Save the policy only after the editor validates it. Then verify the two paths.
From M5, with macOS **Remote Login** enabled on M2:

```sh
tailscale ping -c 1 m2
nc -vz -w 3 m2 22
```

From M2, while the Controller is listening on M5's Tailscale address:

```sh
tailscale ping -c 1 m5
nc -vz -w 3 m5 7443
```

A successful Tailscale ping proves the encrypted peer path, but it does not
prove the TCP grant. Require both TCP checks to connect. A successful peer ping
combined with a TCP timeout was the exact symptom of Tower's missing Controller
grant; do not respond by opening all ports or disabling either machine's
firewall.

Finally, configure M2's Host record with its own stable node ID and the pinned
M5 node ID `nibEFqbuvF11CNTRL`. After the service starts, require the Controller
to accept M2 as that exact authenticated Tailscale node. A friendly name,
MagicDNS name, or Tailscale IP is not a substitute for the stable enrollment
binding.

## Tower outbound GitHub SSH identity

Tower uses a separate, dedicated 1Password SSH identity when it needs to read
private GitHub repositories. This is independent of the `nartctl M5 to tower`
administration key described above: the administration key authenticates M5 to
Tower, while this identity authenticates Tower to GitHub.

The verified Tower values are:

| Field | Verified value |
| --- | --- |
| 1Password CLI | `/usr/bin/op`, version `2.38.1` |
| 1Password agent socket | `~/.1password/agent.sock` |
| Dedicated identity label | `SSH Key - tower` |
| Dedicated identity fingerprint | `SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0` |
| Public-only identity file | `~/.ssh/tower-github.pub` |
| GitHub Ed25519 host fingerprint | `SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU` |
| Private repository proof | `git@github.com:nartc/nartctl.git` |

After installing the 1Password desktop application and CLI on the Host, enable
the 1Password SSH agent and create a dedicated Ed25519 SSH Key item for the
Host. Confirm that the agent socket exists and inspect every identity it exposes:

```sh
command -v op
op --version

export SSH_AUTH_SOCK="$HOME/.1password/agent.sock"

test -S "$SSH_AUTH_SOCK"
ssh-add -l -E sha256
```

At Tower's enrollment checkpoint, the agent exposed exactly the dedicated
`SSH Key - tower` identity shown in the table. Confirm that its public key is
registered with the intended GitHub account before proceeding.

Do not accept GitHub's SSH host key based only on a network scan. Obtain the
currently published host-key fingerprints from GitHub's official documentation,
then compare the scanned Ed25519 fingerprint exactly:

```sh
ssh-keyscan -t ed25519 github.com 2>/dev/null |
  ssh-keygen -lf /dev/stdin -E sha256
```

Only after the fingerprint matches, add GitHub's published public host key to
`~/.ssh/known_hosts`. Re-read the stored entry and require the same fingerprint.

Save the public half of the sole exposed agent identity and verify it. This does
not export or persist the private key:

```sh
export SSH_AUTH_SOCK="$HOME/.1password/agent.sock"
ssh-add -L > "$HOME/.ssh/tower-github.pub"
chmod 0644 "$HOME/.ssh/tower-github.pub"
ssh-keygen -lf "$HOME/.ssh/tower-github.pub" -E sha256
```

Put the specific `github.com` block before the wildcard block in
`~/.ssh/config`, because OpenSSH retains the first value it obtains for most
configuration parameters:

```sshconfig
Host github.com
    HostName github.com
    User git
    IdentityAgent ~/.1password/agent.sock
    IdentityFile ~/.ssh/tower-github.pub
    IdentitiesOnly yes
    ForwardAgent no

Host *
    IdentityAgent ~/.1password/agent.sock
```

Prove both account authentication and private-repository read access without an
inherited `SSH_AUTH_SOCK` environment variable:

```sh
env -u SSH_AUTH_SOCK ssh \
  -o BatchMode=yes \
  -o StrictHostKeyChecking=yes \
  -T github.com

env -u SSH_AUTH_SOCK git ls-remote \
  --exit-code \
  git@github.com:nartc/nartctl.git \
  HEAD
```

GitHub's successful no-shell response exits `1`; the private-repository query
must exit `0`. Tower passed and resolved `HEAD` to
`6aeab5071c5d51110b78abfafe5aa07be24c1c9c`.

This checkpoint proves access for the interactive `nartctower` account only.
The socket is owned by that account, and the `nartctl-host` systemd service runs
as the separate `nartctl` identity with home-directory protection. Do not relax
the socket permissions or expose every desktop-agent identity to the service.

The reviewed service boundary uses the same installed `nartctl-host` binary in
`owner-agent-bridge` mode. The companion systemd unit runs that mode as
`nartctower:nartctl`, reads only the unchanged owner socket, selects the pinned
fingerprint from `/etc/nartctl/host.yaml`, and publishes only that signer at
`/run/nartctl-owner-agent/tower-github.sock`. The main Host configuration points
to the filtered socket; it never points the `nartctl` service at the raw
1Password socket. The bridge rejects agent mutation, locking, extensions,
unselected signatures, and signing payloads over 256 KiB. It permits at most
four simultaneous connections with a 30-minute deadline per connection.

Tower's Phase 1 policy is **owner-present unlock**. After a reboot, after
1Password locks or quits, or when the selected identity has not yet been
authorized for the relay process, Git-dependent acceptance, Prepare, launch, or
recovery reports the recoverable `needs-ssh-unlock` condition. It does not fall
back to HTTPS, loosen the agent socket, substitute another key, destroy the run,
or silently proceed without Git access. Work that does not require a new SSH
signature is not stopped merely because the identity becomes unavailable.

The owner clears the condition by logging into Tower's desktop session,
unlocking 1Password, and authorizing the pinned Tower identity for the narrow
Host relay. A future unattended configuration may replace the Host-local
provider with a read-only GitHub App without changing these run-state semantics;
it is not part of Phase 1.

## Post-SSH Host inventory

After key-only SSH passes, collect the values required to define the release
installer's production filesystem and service contract.

For a systemd Linux Host:

```sh
uname -m
id
findmnt -T /opt
findmnt -T /var/lib
df -h /opt /var/lib
systemctl --version | head -n 1
getenforce
sudo -n true
echo "passwordless_sudo=$?"
```

`sudo -n true` makes no changes. It only reports whether the SSH account can
currently perform a privileged action without an interactive password.

Record the final production decisions after inventory:

```yaml
sshTarget:
stagingDirectory:
hostBinaryPath:
guestBinaryPath:
hostOwner:
hostGroup:
serviceIdentifier:
handshakeCommand:
handshakeExpectedOutput:
rollbackRetentionCount:
```

### Tower inventory result

Tower's inventory established:

- the release platform is Linux AMD64;
- Fedora exposes 6 logical CPUs, 15 GiB RAM with 14 GiB available at the
  capacity checkpoint, and an unused 8 GiB zram swap device;
- `/opt` and `/var/lib` resolve to the same encrypted Btrfs root filesystem, so
  a deliberately chosen same-filesystem layout can support atomic rename;
- systemd is the service manager;
- SELinux is enforcing and its path labels must be preserved or deliberately
  configured;
- `nartctower` is a member of `wheel`, but remote noninteractive sudo is not
  currently available;
- the installer therefore needs a narrow, preconfigured privileged activation
  boundary rather than unrestricted passwordless sudo.

The initial measured Tower capacity configuration is:

```yaml
capacity:
  maxVMs: 3
  maxImageBuilders: 1
  maxAllocatedVCPUs: 6
  maxAllocatedMemoryMiB: 10240
  maxAllocatedDiskGiB: 128
  maxPerVMVCPUs: 4
  maxPerVMMemoryMiB: 8192
  maxPerVMDiskGiB: 64
  defaultVCPUs: 2
  defaultMemoryMiB: 3072
  defaultDiskGiB: 32
storage:
  lowFreeBytes: 42949672960
  criticalFreeBytes: 21474836480
```

Runs may request CPU, memory, and disk independently. Tower rejects any request
above a per-VM ceiling and atomically queues rather than partially admitting a
request that would exceed an aggregate or slot limit. The allocation ceiling
deliberately excludes swap. Tower is dedicated to nartctl, so three ordinary
runs may each use the 2-vCPU, 3-GiB, 32-GiB defaults concurrently. The 10-GiB
aggregate guest-memory ceiling still leaves roughly 5 GiB for Fedora,
Firecracker overhead, and filesystem cache. A run enlarged toward the per-VM
ceiling reduces the number of other runs that can be admitted beside it.

The follow-up runtime inventory established:

- SELinux maps `/opt/nartctl` to `usr_t` and `/var/lib/nartctl` to `var_lib_t`;
- no `nartctl` operating-system user or group exists yet;
- the `kvm` group exists and currently contains only `qemu`;
- `/dev/kvm` is absent;
- Firecracker is not installed;
- no nartctl systemd unit exists yet.

The missing `/dev/kvm` device and Firecracker executable are Phase 1 blockers.
Diagnose KVM before creating the service account or installing Firecracker so
the required device ownership and group membership come from observed Host
state.

KVM diagnosis found:

- CPU: Intel Core i5-9400F;
- `systemd-detect-virt`: `none`, confirming Tower is a physical Host;
- the CPU exposes neither the Intel `vmx` nor AMD `svm` virtualization flag;
- no KVM kernel module is loaded;
- Fedora's `kernel-core` and `qemu-kvm` packages are installed.

The Intel CPU supports hardware virtualization, but firmware is not exposing it
to Fedora. Enable Intel Virtualization Technology (VT-x) in Tower's firmware
before continuing. Do not attempt to install or configure Firecracker until
`vmx`, the KVM modules, and `/dev/kvm` are present after reboot.

For the ASUS PRIME Z370-A, enter Advanced Mode with **F7**, then navigate to
**Advanced → CPU Configuration → Intel Virtualization Technology**, set it to
**Enabled**, and use **F10** to save and reset. This step requires a deliberate
Tower reboot and physical access. VT-d is not required merely to expose KVM for
Firecracker and should not be changed as part of this step.

After enabling VT-x and rebooting, Tower passed the KVM gate:

```text
vmx
kvm_intel loaded
kvm loaded
/dev/kvm present with SELinux type kvm_device_t
```

The missing-KVM blocker is resolved.

Phase 1 pins the following Firecracker prerequisite:

| Field | Pinned value |
| --- | --- |
| Version | `v1.15.1` |
| Architecture | `x86_64` |
| Release asset | `firecracker-v1.15.1-x86_64.tgz` |
| Size | `7622285` bytes |
| SHA-256 | `d4a32ab2322d887ca1bc4a4e7afa9cc35393e6362dfc2b3becb389d362e4275a` |

Download into an unprivileged temporary directory, verify the exact byte count
and digest before extraction, and inspect the archive contents before copying
either `firecracker` or `jailer` into a root-owned location. A different release
requires an explicit repository-contract update.

Tower's initial download passed the pinned outer checks: the archive was exactly
`7622285` bytes, its SHA-256 matched, and its listing contained one relative
`release-v1.15.1-x86_64/` tree with the expected `firecracker` and `jailer`
binaries. After extraction, verify every file against that tree's `SHA256SUMS`
manifest and confirm both binaries report `v1.15.1` before any privileged copy.

The extracted tree passed every entry in `SHA256SUMS`. The Firecracker and
Jailer executables were both static PIE x86-64 ELF binaries and reported
`Firecracker v1.15.1` and `Jailer v1.15.1`, respectively. The verified staging
tree was `/tmp/tmp.GEWun3DSae/release-v1.15.1-x86_64`; treat this temporary path
as disposable after the root-owned installation is verified.

The approved root-owned production layout is:

```text
/opt/nartctl/prerequisites/firecracker/
  releases/v1.15.1/       # complete verified upstream release tree
  current -> releases/v1.15.1
/usr/local/bin/firecracker -> /opt/nartctl/prerequisites/firecracker/current/firecracker
/usr/local/bin/jailer -> /opt/nartctl/prerequisites/firecracker/current/jailer
```

Each version directory also contains relative `firecracker` and `jailer`
symlinks to its versioned executables. Install a new root-owned version directory
without modifying an existing one, then atomically replace `current`. Keep the
stable `/usr/local/bin` links pointed at `current`.

The pre-install destination check found all four targets absent. `/opt` and
`/usr/local/bin` reside on the same encrypted Btrfs root filesystem. SELinux's
expected types are `usr_t` for the Firecracker tree under `/opt` and `bin_t` for
the two stable links under `/usr/local/bin`.

The root-owned installation completed successfully. Both stable commands resolve
through `current` to the pinned executables, and both still report `v1.15.1`.
Running `restorecon -F` after publishing the symlinks normalized their complete
SELinux contexts to `system_u:object_r:usr_t:s0` for `current` and
`system_u:object_r:bin_t:s0` for the two `/usr/local/bin` links.

An unprivileged smoke test then confirmed read/write access to `/dev/kvm`,
started the installed Firecracker API on a unique Unix socket, and received
`{"firecracker_version":"1.15.1"}` with HTTP 200. Firecracker terminated after
the bounded test, and a process check confirmed that no Firecracker process was
left running. This proves the installed binary and API prerequisite path; the
Phase 1 live-platform gate still requires booting the pinned guest kernel and
root filesystem under the eventual Host service identity.

### Tower rootless Docker prerequisite

Docker is the architecture-native base-disk construction boundary, not the VM
runner or a socket exposed to Sandboxes. Tower runs one rootless daemon owned by
the dedicated `nartctl` service identity. Do not start or enable the rootful
`docker.service` or `docker.socket`, and do not add either `nartctower` or
`nartctl` to the root-equivalent `docker` group.

Tower was qualified on Fedora 44 with Docker Engine and CLI `29.7.1`, containerd
`2.2.6`, RootlessKit `3.0.2`, slirp4netns `1.3.1`, cgroup v2, and the overlayfs
containerd snapshotter. Install the official Docker RPM repository and packages:

```sh
sudo dnf config-manager addrepo \
  --from-repofile https://download.docker.com/linux/fedora/docker-ce.repo

sudo dnf install \
  docker-ce \
  docker-ce-cli \
  containerd.io \
  docker-buildx-plugin \
  docker-compose-plugin \
  docker-ce-rootless-extras \
  systemd-container \
  slirp4netns \
  fuse-overlayfs
```

Before accepting Docker's repository key, verify fingerprint
`060A 61C5 1B55 8A7F 742B 77AA C52F EB6B 621E 9F35`. Package installation must
leave the rootful units inactive and disabled.

Rootless Docker requires `newuidmap`, `newgidmap`, and one collision-free block
of at least 65,536 subordinate UIDs and GIDs. Inspect all existing allocations
before choosing ranges; the following values are Tower's verified local record,
not portable defaults:

```text
nartctower:524288:65536
nartctl:589824:65536
```

Tower assigned the second range and enabled the service account's persistent
user manager with:

```sh
sudo usermod \
  --add-subuids 589824-655359 \
  --add-subgids 589824-655359 \
  nartctl

sudo loginctl enable-linger nartctl
sudo systemctl start user@967.service
```

UID `967`, its `/run/user/967` runtime directory, and both subordinate ranges
are machine-local values. A different Host must discover its assigned UID and
select non-overlapping subordinate ranges rather than copying Tower's numbers.

Because `nartctl` has a nologin shell, use a real systemd user session rather
than `sudo su` to install its rootless daemon:

```sh
sudo machinectl shell nartctl@ \
  /usr/bin/dockerd-rootless-setuptool.sh install
```

The setup creates and enables
`/var/lib/nartctl/.config/systemd/user/docker.service`, stores engine data below
`/var/lib/nartctl/.local/share/docker`, and publishes the socket at
`/run/user/967/docker.sock`. Tower's reviewed Host configuration records:

```yaml
docker:
  binaryPath: /usr/bin/docker
  host: unix:///run/user/967/docker.sock
  ownershipMode: rootless
  expectedArchitecture: amd64
```

The lingering user manager and `nartctl-host.service` are independent systemd
service graphs. On Tower's first qualified unclean reboot, the Host process
started before rootless Docker had published that socket. The daemon recovered
normally moments later, but the original one-shot Host inspection remained
stale and reported `ready=false`. The Host now repeats the same strict
inspection within a bounded 30-second startup stabilization window before
publishing local status and `HostHello`. This is application-level ordering;
do not hard-code Tower's machine-local UID into the portable system unit.

The system `nartctl-host.service` keeps `/home` and `/root` inaccessible and
mounts `/run/user` read-only in its service namespace. This permits connection
to the service identity's socket without allowing the Host agent to modify user
runtime directories. Rootless Docker's reported `No cpuset support` warning is
accepted on Tower: the required `--cpus`, memory, PID, and cgroup-v2 limits were
enforced successfully and do not use Docker's cpuset option.

#### Host unit compatibility with rootless Docker

The application-release transaction does not install or replace
`/etc/systemd/system/nartctl-host.service`. It installs the Host, Guest,
image-builder, manifest, and Host configuration described by schema v3. Treat
the systemd unit as a separately versioned deployment prerequisite: before
activating a release that introduces a new runtime dependency, compare the
installed unit with `deploy/systemd/nartctl-host.service`, install any reviewed
unit change atomically, run `systemctl daemon-reload`, and inspect the effective
properties before retrying the application release.

Tower exposed this requirement during the `v0.3.1` upgrade. Its original
bootstrap unit used `ProtectHome=yes`. In the Host service's mount namespace,
that setting made `/run/user` inaccessible even though rootless Docker and
`/run/user/967/docker.sock` were healthy and directly usable by `nartctl`.
Consequently, the required Docker readiness check returned permission denied,
the downstream image-builder check was unavailable, the Host reported
`ready=false`, and the installer's bounded status handshake rolled the attempted
release back to `v0.2.2`.

SELinux also recorded denied `nnp_transition` attempts from Docker processes,
but those records were not the cause of the socket failure. The decisive test
was namespace-specific: the socket worked directly as `nartctl` but its parent
path was hidden inside the running Host service's mount namespace.

The reviewed unit fixes that boundary with:

```ini
ProtectHome=read-only
InaccessiblePaths=/home /root
```

This leaves real home directories inaccessible while allowing the service to
traverse the rootless daemon's runtime path. Verify the loaded unit and the
socket from the Host service's mount namespace after every such change:

```sh
systemctl show nartctl-host.service \
    --property=ProtectHome \
    --property=InaccessiblePaths \
    --property=NeedDaemonReload

host_pid="$(systemctl show nartctl-host.service --property=MainPID --value)"

sudo nsenter \
    --target "$host_pid" \
    --mount \
    --user \
    --preserve-credentials \
    runuser -u nartctl -- \
    env \
        HOME=/var/lib/nartctl \
        XDG_RUNTIME_DIR=/run/user/967 \
        DOCKER_HOST=unix:///run/user/967/docker.sock \
        /usr/bin/docker info \
        --format 'version={{.ServerVersion}} architecture={{.Architecture}} security={{json .SecurityOptions}}'
```

Discover the service UID and resulting runtime path on each Host; `967` is
Tower-specific. A successful check must identify the expected architecture and
include `rootless` in Docker's security options.

Tower installed the corrected unit with SHA-256
`b07d7e8679c241e9b0ca130d5c1a00cc90d3f258c90828dc9afb62cbb19b24db`
and retained the bootstrap unit at
`/etc/systemd/system/nartctl-host.service.pre-docker-00b821a2`. After
`daemon-reload` and a successful restart, the same `v0.3.1` transaction loaded
and verified the trusted builder image and completed its Host readiness
handshake.

A transient systemd probe using the production `nartctl` UID/GID, the Host's
`unconfined_service_t` SELinux domain, `NoNewPrivileges=yes`, the same protected
home and filesystem settings, and the same restricted address-family set
successfully queried Docker `29.7.1` through the rootless socket. SELinux logged
denied attempts to transition Docker children into `container_runtime_t`; with
`NoNewPrivileges` the children correctly remained in the existing
`unconfined_service_t` Host domain and the Docker request completed. A probe
started directly as systemd's `init_t` domain is not equivalent and was rejected
by SELinux, as expected.

Tower's live qualification used the exact AMD64 Debian base digest pinned by the
image-builder release job and passed a disposable container with no network, a
read-only root filesystem, `no-new-privileges`, no capabilities, 128 PIDs, two
CPUs, 2 GiB memory with no additional swap, and a bounded private tmpfs. The
container printed `restricted_container=passed` and exited `0`. This gate proves
the daemon path and builder-style restrictions; loading and exercising the
immutable nartctl image-builder remains part of the matching release gate.

#### Tower v0.3.1 image-builder checkpoint

Before installing the first schema-v3 application release, Tower upgraded the
fixed helper to SHA-256
`e7f28f86256efef38cdb407ab7d1b389c37c9289a4e92e5712ff04f3fafb175d`.
The prior schema-v2 helper remains recoverable at
`/usr/local/libexec/nartctl-install-host.schema-v2-6b47267e`. The narrow
passwordless boundary remained intact: the fixed helper could be invoked
without a password and rejected empty staging, while unrelated noninteractive
sudo still required a password.

After correcting the systemd unit, the exact `v0.3.1` transaction succeeded
with these verified identities:

| Item | Verified identity |
| --- | --- |
| Release commit | `49365ef22d6a64b7e2713608677ad60467ba712f` |
| Host configuration SHA-256 | `62f6ebfca005f5eba41670d9c2ed5674f3ddca293291e34454238384ba987bf4` |
| Builder image ID | `sha256:9a80e6895c3614aabe5dc61582f75696165c301736c0313e3b05a7b46bfbce7f` |
| Docker engine | Rootless `29.7.1`, `linux/amd64` |
| Firecracker and Jailer | `1.15.1` |

The Host reported protocol version `1` and `ready=true`; every required doctor
check was ready, the authenticated Controller session reconnected, installer
staging was empty, and no configuration rollback file remained. The doctor
command still exited `1` solely because the optional Git SSH identity was in its
approved `needs-owner-unlock` state. Release retention contained the active
`v0.3.1` and immediately preceding successful `v0.2.2` releases.

#### Phase 1 Controller-driven base-image drill

The first end-to-end base-image reconciliation requires release `v0.4.1`
because the Controller, CLI, Host desired-state loop, and installed Host/Guest
pair must all carry the same new protocol-v2 contract. `v0.4.0` introduced that
protocol but its Controller archive predated the strict M5 installer and did not
contain embedded release identity, so the installer intentionally rejects it
rather than accepting a legacy exception. Install both M5 and Tower from the
exact immutable `v0.4.1` release before registering the reviewed Environment.
Do not run the source-tree CLI against an older installed Controller or request
an older Guest version from the upgraded Host.

The reviewed input is
`deploy/environments/debian-13-slim-v0.4.1.json`. It is revision 2 of the stable
`debian-13-slim` Environment, pins Debian's AMD64 OCI
source by digest, selects `linux-amd64-firecracker-v1`, carries stable random
Environment/revision IDs, and requests the exact `v0.4.1` Guest. It contains no
secret and no preparation commands. From M5, with the installed Controller
running and Tower enrolled and connected:

```sh
nartctl environment register \
  /absolute/path/to/nartctl/deploy/environments/debian-13-slim-v0.4.1.json

nartctl image build \
  --environment-revision-id db54f4a5-a18c-479f-bdbf-f2814ce1b3e0 \
  --host tower \
  --disk-gib 4 \
  --vcpus 2 \
  --memory-mib 2048
```

Registration is immutable and idempotent: replaying identical content returns
the existing revision, while reusing either immutable identity for different
content is a conflict. The build response is `pending` and supplies its random
`buildId`. Poll only that identifier:

```sh
nartctl image get <build-id>
```

Success must report `status: "succeeded"`, the Host-local content-addressed
`baseImageId`, a `sha256:` disk digest, and whether a previously validated cache
entry was reused. The artifact remains private under Tower's
`/var/lib/nartctl/images/base/<baseImageId>/`; it is not uploaded to GitHub or
copied to M5. A failure is terminal and includes bounded diagnostic detail. The
Host's hard capacity ledger remains authoritative, and a Guest-version,
platform, source-digest, Docker, builder, disk, or publication mismatch fails
closed before the Controller removes the intent.

The Controller sends build work only through the authenticated outbound Host
session. There is no Tower-side build command, direct Docker instruction in the
operator workflow, project recipe execution, Template preparation, or Git/SSH
dependency in this drill. After the live result is recorded, repeat the same
build request once: it receives a new request ID but must return the same
content-addressed `baseImageId` with `cached: true` after validating the retained
manifest and disk.

The first live revision-2 request exposed a Docker 29 compatibility boundary:
an image with no labels can omit `Config.Labels` rather than returning an empty
map. Release `v0.4.2` accepts that valid representation while retaining strict
label validation for the nartctl builder image. Because the Host deliberately
requires the requested Guest version to match its active release, the retry uses
reviewed revision 3 from
`deploy/environments/debian-13-slim-v0.4.2.json`. It preserves the Environment,
source image, platform, resources, and empty preparation list; only the immutable
revision identity and requested Guest release advance. Register revision 3 and
submit a new build rather than retrying the terminally failed build ID:

```sh
nartctl environment register \
  /absolute/path/to/nartctl/deploy/environments/debian-13-slim-v0.4.2.json

nartctl image build \
  --environment-revision-id fd811085-595e-43af-a858-3824155d0f60 \
  --host tower \
  --disk-gib 4 \
  --vcpus 2 \
  --memory-mib 2048
```

#### Tower v0.4.2 base-image checkpoint

The revision-3 live drill completed successfully against Tower. Build
`603d63d4-145c-4d4d-8cba-f3caf0a4aed5` published base image
`c37f55206383c3de943c6922b75637bfa925f87755c603c88aae805f73a729c6`
with disk digest
`sha256:3692ffc721d0bc129c55611453eed926967369b62eaf86543812217ebf808268`.
The identical second request, build
`8b6c5b74-800b-4316-9d21-2f05abd26b8c`, returned the same identities with
`cached: true` after validating the retained artifact.

Tower stores the result at
`/var/lib/nartctl/images/base/c37f55206383c3de943c6922b75637bfa925f87755c603c88aae805f73a729c6`.
The directory is owned by `nartctl:nartctl` with mode `0700`; its
`manifest.json` and 4-GiB `disk.raw` are owned by the same service identity with
mode `0600`. The manifest records format `nartctl-base-image-v1`, the pinned
Debian source digest, protocol-v2 Guest and builder release `v0.4.2` at commit
`c60141a4a8ec2fdbfc2a99053a724bf4386dc894`, an ext4 disk, 3,265 rootfs
entries, and 78,613,250 unpacked bytes. An independent `sha256sum` of
`disk.raw` matched the manifest and Controller result exactly.

#### Next Phase 1 Firecracker lifecycle drill (`v0.5.0`)

The next minor release advances the Host protocol to version 3 and the install
manifest to schema 4. It adds the pinned Firecracker kernel to the immutable
Host release and adds one Controller-owned Sandbox exercise. The exercise is not
a general command runner: the operator supplies only a successful base-image
build ID, and the Host executes one fixed marker-write/cold-boot/marker-read
proof before destroying the private VM and disk.

The pinned Tower kernel contract is:

| Field | Pinned value |
| --- | --- |
| Firecracker compatibility | `v1.15` |
| Linux kernel | `6.1.155` |
| Architecture | AMD64 |
| Release asset | `nartctl-kernel_v0.5.0_linux_amd64` |
| Size | `44279576` bytes |
| SHA-256 | `e20e46d0c36c55c0d1014eb20576171b3f3d922260d9f792017aeff53af3d4f2` |
| Installed path | `/opt/nartctl/current/vmlinux` |

Before installing `v0.5.0`, upgrade Tower's fixed privileged helper to the
schema-4 build from the exact released source commit. Preserve the existing
schema-3 helper under a digest-named backup, verify both local and remote
SHA-256 values, use an atomic root-owned rename, restore the canonical SELinux
label, and repeat the narrow-sudo proof. Do not stage a schema-4 transaction
through the schema-3 helper. The exact one-time commands and derived digest are
captured at the live checkpoint after the release commit exists.

Install M5 and Tower from the same immutable release. For the private repository,
resolve the read-only Contents token only into each installer process:

```sh
NARTCTL_GITHUB_TOKEN="$(op read 'op://Chau Personal/nartc GitHub PAT/api_pat')" \
  mise run install:m5 -- v0.5.0

NARTCTL_GITHUB_TOKEN="$(op read 'op://Chau Personal/nartc GitHub PAT/api_pat')" \
  mise run install:host -- tower v0.5.0
```

Restart the installed Controller with `nartctl-controller`, confirm `/health`,
and require Tower to reconnect under protocol 3. Then register reviewed
Environment revision 4 and construct a fresh protocol-3 base image; the retained
`v0.4.2`/protocol-2 disk is intentionally incompatible with the new Guest:

```sh
nartctl environment register \
  /absolute/path/to/nartctl/deploy/environments/debian-13-slim-v0.5.0.json

nartctl image build \
  --environment-revision-id abff653a-c6fe-46a2-8ae1-e3350ac7722e \
  --host tower \
  --disk-gib 4 \
  --vcpus 2 \
  --memory-mib 2048

nartctl image get <build-id>
```

After the build reports `succeeded`, start and poll only the closed lifecycle
exercise:

```sh
nartctl sandbox exercise --base-image-build-id <successful-build-id>
nartctl sandbox get <exercise-id>
```

Acceptance requires `status: "succeeded"`, two distinct Guest boot IDs, two
successful bounded command observations, and decoded stdout equal to
`nartctl-cold-boot-proof\n` on both boots. Tower must have no running Firecracker
process and no remaining runtime or writable-disk directory for that exercise;
its owner-only terminal result remains under
`/var/lib/nartctl/sandbox-exercises/<exercise-id>.json` for exact replay. The
Controller must return the same recorded result after restart without asking
Tower to run it again.

The first live `v0.5.0` exercise reached the real Firecracker/Guest command
boundary but correctly failed its cold-boot check. Exercise
`51953a63-e060-4b1c-ba88-26d5b076e7e6` used base-image build
`4adde489-f73c-4917-80a2-a5033ea77da6`, base-image ID
`745d5205d646b9ae46410500f1b115ec4704be4e17c5649fdbf6aeba56841bbe`,
and disk digest
`sha256:4ed2158d9589ae7280e426a2e030c7bec1cf60b5cf91e374442204f7726df89d`.
Boot one reported the marker write successfully, but the fixed command did not
flush the file-backed filesystem before the Host stopped Firecracker. The cold
boot therefore returned `cat: /workspace/.nartctl-cold-boot-proof: No such file
or directory`. This is retained as a terminal failed result; it is not retried
or overwritten.

The `v0.5.1` retry adds `/usr/bin/sync -f
/workspace/.nartctl-cold-boot-proof` between the fixed write and readback. The
Host may stop boot one only after that barrier succeeds. Register Environment
revision 5 from `deploy/environments/debian-13-slim-v0.5.1.json`, build a fresh
matching base image, and create a new exercise ID. Acceptance remains the same,
plus the first command observation must prove the durability-barrier command
completed successfully.

#### Successful Phase 1 Firecracker lifecycle checkpoint (`v0.5.1`)

Release `v0.5.1` at commit
`b1e26e75598885b327d069d2d4301e286a1842de` was installed on M5 and Tower.
Tower started Host PID `108780` with protocol 3, builder image
`sha256:8943d7882e760241bc70b4ed5392e7f558caf5460b7bf088e395e84f81df4e26`,
and no install warnings. The schema-4 privileged helper remained
`/usr/local/libexec/nartctl-install-host` with SHA-256
`0afb5229b1b592f6f32e2c0b8fe71fecf94cb1074786467184808fb79242e507`;
the retained schema-3 helper has SHA-256
`e7f28f86256efef38cdb407ab7d1b389c37c9289a4e92e5712ff04f3fafb175d`.
Environment revision 5
`f6e7df9c-34cb-4cb1-a89c-782b38735d6b` produced uncached base-image build
`67b469ae-f93e-4ed6-ad15-2cc9b39bb02c`, base-image ID
`c15ff327bef9de6c0296fee1d206df3aea666542172bfb41b0910b44f83364ee`,
and disk digest
`sha256:ac0ec72bfe234438f0be4f3724084ac59511d5a2e9b5ac5c4684f2452f88618a`.

Exercise `9354cbc3-a8df-42f3-8d67-fa79c21068ae` completed successfully. Its
first Guest boot ID was `45b9c716-d370-47b1-872a-7e7b1b29b892`; its cold-boot
Guest ID was `c37b66e9-24b7-4586-a5ba-2f14a6add2b6`. Both fixed commands exited
zero without timeout or truncation, and both returned the base64 encoding of
`nartctl-cold-boot-proof\n`. After completion, Tower had no Firecracker process
and neither the writable-disk nor runtime directory remained.

The owner-only Host result remained a `0600` `nartctl:nartctl` file of 1,109
bytes with SHA-256
`a81ceefb284b02d98c4ce66bb391bd110e9073589267238102c51372859c63ba` and
mtime epoch `1785984178`. Restarting the Controller under incarnation
`ec127252-cc01-4aa8-96af-3e1ca292ee2d` returned the identical terminal record;
the Host file digest and mtime did not change, no Firecracker process appeared,
and Tower authenticated to the new Controller incarnation. This satisfies the
Phase 1 create, Guest command, durable-disk cold boot, second command, destroy,
and Controller-replay acceptance boundary.

#### Phase 1 Host recovery checkpoint (`v0.6.0`)

Immutable release `v0.6.0` at commit
`e83f15c1d4a2a5b7243fc57f3c30dbe50e59b57d` was installed on M5 and Tower.
Tower activated Host PID `143917` with protocol 4, builder image
`sha256:63613b2bf67a9c9906bc69586f650d227f48ad0c6196e8c8e7551c013d2469c7`,
and no install warnings. Controller incarnation
`9a837813-cdf7-4766-8b41-22ad99760047` accepted the authenticated Host session
and transactionally persisted Tower's initial recovery snapshot as
`synchronized`. The snapshot recorded kernel boot ID
`dbf37287-45b6-4928-9a7c-4d067f437e1c`, classification `unknown`, and an empty
Sandbox inventory, which is the expected first-marker state.

Restarting only `nartctl-host.service` preserved that kernel boot ID and
started Host PID `144690`. The durable lifecycle marker advanced to a new
running session, the Host reauthenticated to the same Controller incarnation,
and Controller recovery state became `same-host-boot`. Both Controller boot-ID
columns and the Host-reported previous boot ID matched the live Tower boot ID,
`boot_changed` remained `0`, and the synchronized Sandbox inventory remained
empty. The immediate status command issued during systemd restart briefly
observed the expected gap between the old process marking itself clean and the
new process creating `/run/nartctl/host.sock`; the subsequent bounded status
reported v0.6.0, protocol 4, PID `144690`, and `ready: true`.

#### Firecracker runtime-state smoke checkpoint (`v0.6.1`)

Immutable release `v0.6.1` at commit
`47033ffbf6edfa8a54c0abee9294478909dedcda` was installed on M5 and Tower.
Tower activated Host PID `197125` with protocol 4, builder image
`sha256:d4654b03afaee796b4e0235a54bc5a8e47acc0b81eb58168a5aeec094a0892c1`,
configuration digest
`sha256:62f6ebfca005f5eba41670d9c2ed5674f3ddca293291e34454238384ba987bf4`,
and no warnings. It authenticated Controller incarnation
`cbbb6e9d-4b8f-4876-8fa3-170246bf4bd5`.

Reviewed Environment revision 6 is
`6169b0ab-6110-4e66-a6f5-ea6d730bd5fb`. Its exact v0.6.1 Guest and the pinned
Debian 13 digest produced uncached base-image build
`83c7f9cd-e96d-49d4-af97-9c1e96720439`, base-image ID
`e70965599823dccdf667ba8569c64022eb2d7eadeab91b916b11eaeddc101ed2`,
and disk digest
`sha256:e04968fbe2105c2d314b482686af18d0bb56ec138b44a0cfcbe8a09ddf5a3171`.

Exercise `5113f5b3-e62b-4886-aabd-cac87c209b8c` completed successfully. Its
first Guest boot ID was `d129aaad-3de4-4055-9226-17a6c4c7c5a9`; its cold-boot
Guest ID was `32a3aa67-2add-4339-8e16-19b7b3c1cbbb`. Both bounded commands
exited zero without timeout or truncation and returned
`nartctl-cold-boot-proof\n`. The exact release source includes
`/usr/bin/sync -f /workspace/.nartctl-cold-boot-proof` between the marker write
and readback.

After completion Tower had no exact `firecracker` process, and both the
writable-disk and runtime directories for the exercise were absent. The Host
retained
`/var/lib/nartctl/sandbox-exercises/5113f5b3-e62b-4886-aabd-cac87c209b8c.json`
as a `0600` `nartctl:nartctl` file with canonical `var_lib_t` labeling, size
1,109 bytes, mtime epoch `1786108184`, and SHA-256
`f3be07122b4fb83135859f7dbd451254c02dc2712080743d787bf4de23738406`.
The file is deliberately wrapped as schema version 1 with separate immutable
`intent` and terminal `observation` objects.

This smoke test proves the v0.6.1 runtime-state schema can complete the normal
create, command, cold-boot, second-command, and destroy path. The earlier
v0.5.1 checkpoint remains the live Controller-replay proof. A physical Tower
reboot or Host-service interruption while a VM is active was deliberately not
performed here, so the changed-boot stale-process fencing remains covered by
the deterministic recovery tests rather than claimed as a live proof.

#### Binary-metadata-v2 helper transition (`v0.8.2`)

Release `v0.8.1` added the closed `nartctl-binary-v2` Host/Guest identity with
an embedded `protocolVersion`, but its install manifest incorrectly remained at
schema 4. Tower's existing schema-4 helper rejected the additional field while
verifying the unpublished Host with `json: unknown field "protocolVersion"`.
The rejection occurred before publication or activation, leaving Tower healthy
on `v0.7.0`. Do not bypass that strict decoder or retry `v0.8.1`.

Release `v0.8.2` at commit
`58ae5c45d375722b044c83a903d8d65c7aa19d02` advances the privileged install
manifest to schema 5. Schema 5 explicitly covers the binary-metadata-v2 format
and requires the helper to verify matching positive Host and Guest protocol
versions. The clean exact-tag schema-5 helper is a static Linux AMD64 ELF with
SHA-256
`c8a58da99a04c7bd202670aa66c6129ae9975113042573af2233175c451fe702`.
Preserve the installed schema-4 helper, whose recorded SHA-256 is
`0afb5229b1b592f6f32e2c0b8fe71fecf94cb1074786467184808fb79242e507`,
under a digest-named schema-4 backup before atomically installing the schema-5
binary. Restore the canonical SELinux label and repeat the narrow-sudo proof.
Only then may the v0.8.2 application transaction be staged.

The live schema-5 helper upgrade preserved the prior helper at
`/usr/local/libexec/nartctl-install-host.schema-v4-0afb5229`. Both files are
root-owned executable static Linux AMD64 binaries with canonical `usr_t`
labels, and their SHA-256 values match the two digests above. After invalidating
the ordinary sudo timestamp, the fixed helper still ran without a password and
rejected empty staging, while unrelated passwordless sudo remained denied.

The subsequent v0.8.2 application transaction exposed a second duplicate
schema literal: the privileged helper published schema 5 successfully, but the
Host image-builder readiness and base-image readers still required schema 4.
The Host never became ready, and the transaction restored healthy v0.7.0. Do
not retry v0.8.2.

Release `v0.8.3` at commit
`3e68745cfdab3ac49045fa93cbdd54bde60785a2` makes the privileged publisher,
Host readiness, and base-image loader consume one shared Go schema constant.
The live transaction activated Tower PID `219856` with protocol 5, schema-5
installed manifest, builder image
`sha256:147de9ebc3fc3138a947661cdda6cadb1eafecb39fb1e0f0679813fc37c6b787`,
configuration digest
`sha256:62f6ebfca005f5eba41670d9c2ed5674f3ddca293291e34454238384ba987bf4`,
and no warnings. The service is loaded, active, running, and enabled; fixed
installer staging is empty. M5 Controller v0.8.3 started incarnation
`9f6c744f-c7e5-4f74-a33a-64886ba936c5`, and Tower authenticated that exact
Controller incarnation as pinned node `nibEFqbuvF11CNTRL`.

During a running exercise, Firecracker stdout, stderr, and the Guest serial
console are appended to
`/var/lib/nartctl/runtime/sandboxes/<exercise-id>/console.log`. The current
successful and failed terminal cleanup removes that runtime directory, so
completed exercises retain only the Host journal, bounded command observations,
and terminal result. Post-completion VM-console inspection requires a separate
bounded, owner-only log-retention feature; it must not weaken runtime cleanup or
turn the exercise into a general Host command surface.

Deleting a shared cached base image is not part of this operator action. The
separate prepared-source deletion proof remains the next explicit Phase 1
storage-lifetime gate once prepared-image lifecycle and pruning exist; nartctl
must never silently delete a reusable base-image cache entry merely to perform
this exercise.

The approved Tower service identity is the `nartctl` system user and primary
group, with `/var/lib/nartctl` as its home/state directory,
`/usr/sbin/nologin` as its shell, and `kvm` as a supplementary group. Root owns
`/etc/nartctl` with group read/traverse access for `nartctl`; `nartctl` owns its
state directory. The eventual `nartctl-host.service` creates `/run/nartctl` with
systemd's `RuntimeDirectory=nartctl` directive rather than relying on a manually
preserved volatile directory.

Tower now has that identity as UID `967` and GID `964`; those numeric values are
observed machine-local allocations, not portable configuration. The `kvm` group
contains `nartctl`, both `/etc/nartctl` and `/var/lib/nartctl` have canonical
SELinux labels and mode `0750`, and the service account proved read/write access
to `/dev/kvm` before successfully executing Firecracker `v1.15.1`.

The approved application layout publishes the matched Host binary, Guest
binary, and install manifest together under `/opt/nartctl/releases/vX.Y.Z/`,
then atomically points `/opt/nartctl/current` at that version. The stable local
diagnostic path is `/usr/local/bin/nartctl-host`, linked through `current`.
Retain the active version and the immediately preceding successful version.

`nartctl-host.service` runs `/opt/nartctl/current/nartctl-host serve --config
/etc/nartctl/host.yaml` as `nartctl`. systemd creates `/run/nartctl`; the service
listens on `/run/nartctl/host.sock`, and `nartctl-host status --json` performs
the local compatible-version handshake. Restart or handshake failure restores
the prior `current` link and restarts the prior release. The unit may be
installed and validated while disabled, but do not enable or start it until a
verified Host release and `/etc/nartctl/host.yaml` are present.

The approved noninteractive installation boundary uses the fixed staging path
`/var/tmp/nartctl-installer/incoming`, owned by `nartctower:nartctower` with mode
`0700`. The root-owned executable `/usr/local/libexec/nartctl-install-host`
accepts no arguments and is the only command granted to `nartctower` through a
passwordless rule in `/etc/sudoers.d/nartctl-installer`. The helper validates
the fixed staging contents, writes only the approved application release and
Host configuration paths, controls only `nartctl-host.service`, performs the
local handshake and rollback, and accepts no caller-selected command, path,
service, or environment override.

Tower's bootstrap installation completed with these exact files:

| Destination | Owner and mode | SHA-256 |
| --- | --- | --- |
| `/usr/local/libexec/nartctl-install-host` | `root:root`, `0755` | `c98b99fe7eef3b40c5ccdd1c813e280425950c9867558def30f1573a8a0e8043` |
| `/etc/systemd/system/nartctl-host.service` | `root:root`, `0644` | `00b821a26c95b184e64a69d435167f48c8f7e012bc2fcb20e79eb1dd40a7634b` |
| `/etc/sudoers.d/nartctl-installer` | `root:root`, `0440` | `a8b4ed83d34bac5b92f1cd01cbc9e0c0a08e81238cad743ebebf002b9864aa1d` |

`visudo` parsed the installed rule successfully. After `daemon-reload`, systemd
reported the unit as loaded, disabled, and inactive. The executable, unit, and
sudoers rule have the expected `usr_t`, `systemd_unit_file_t`, and `etc_t`
SELinux types. Fedora has no default pathname label for the custom
`/var/tmp/nartctl-installer` child, so `restorecon` emitted a warning and
preserved `user_tmp_t` on that root-owned `0755` parent and its
administrator-owned `0700` incoming directory.

After invalidating the ordinary sudo timestamp, the literal approved helper ran
without a password and rejected the empty staging directory with the expected
missing `install-manifest.json` error. An unrelated `sudo -n /usr/bin/true`
still failed with `a password is required`. Both commands exited `1` for these
different expected reasons, proving that the `NOPASSWD` grant is limited to the
fixed helper rather than the administrator account generally.

The initial helper used install-manifest schema v1 and staged only the Host and
Guest binaries. Before any release that requires a changed Host configuration,
upgrade the fixed helper to the schema-v2 build from exact source commit
`c7439196700cfb5b63e1685b79a9b414dabebadf`, whose SHA-256 is
`6b47267eb8d6d51a0df8bfe95f7a6ab3b10a23acfa35ad9c84a84c6a9a93b65b`.
The previous schema-v1 helper remains recoverable at
`/usr/local/libexec/nartctl-install-host.schema-v1-c98b99fe`. Schema v2 stages
the reviewed `deploy/hosts/tower/host.yaml` with the two release binaries,
verifies all three digests and the strict configuration schema, and activates
the release and `/etc/nartctl/host.yaml` in one rollback-capable transaction. A
failed switch, restart, or compatible-version handshake restores both the prior
`current` link and prior configuration before restarting the old service. Do
not install a schema-v2 release/configuration pair through the old schema-v1
helper.

### First production Host release

Before the first release activation, copy the reviewed
`deploy/hosts/tower/host.yaml` from M5 and verify its SHA-256 is
`2f074f609d21826c49b89af0d93818f09f077bcc89681286616d179c722ccdee`.
Install it as `/etc/nartctl/host.yaml` with owner `root`, group `nartctl`, mode
`0640`, and the canonical `etc_t` SELinux type. The `nartctl` service identity
must be able to read it.

The first immutable install used `mise run install:host -- tower v0.2.1` from
M5. The installer selected commit
`30e41eac07c287bc43b14e0a03be59fe5d034cdb`, reported no previous release or
warnings, activated PID `31167`, and completed a ready protocol-v1 handshake.
The installer emptied `/var/tmp/nartctl-installer/incoming` after activation.

After the first release exists, create the one-time stable diagnostic link and
normalize its SELinux label:

```sh
sudo ln -s \
    /opt/nartctl/current/nartctl-host \
    /usr/local/bin/nartctl-host

sudo restorecon -Fv /usr/local/bin/nartctl-host
```

The resulting link is root-owned, has the `bin_t` type, and remains unchanged
when future installs atomically switch `/opt/nartctl/current`. Enable
`nartctl-host.service` only after the verified release and production
configuration are present. Tower's first activation finished with the unit
loaded, active, and enabled.

Production `inventory --json` then reported core `ready: true` with the approved
3-VM capacity policy, normal storage pressure, KVM read/write access, and
Firecracker/Jailer `1.15.1`. Production `doctor --json` exited `1` only because
the non-required Git SSH identity remained in its approved
`needs-owner-unlock` state; every required check was ready.

### Transactional v0.2.2 upgrade and Controller session

The first schema-v2 transaction used `mise run install:host -- tower v0.2.2`
from exact source commit `c7439196700cfb5b63e1685b79a9b414dabebadf`. Because
the repository is private, the owner resolved the read credential from
1Password only into the M5 installer process; no token crossed SSH or persisted
in staging. The installer selected immutable release commit
`927590f591806daabdc08bab30b45dbf2d0150ce`, activated PID `37052`, retained
`v0.2.1`, and reported no warnings. Its returned configuration digest matched
the reviewed `deploy/hosts/tower/host.yaml` SHA-256
`22d44362aa067a3894bf9ae364bcb94557805dbc27fd36c9dbc1acd9101a48e0`.
Tower had an active, enabled service, an empty installer staging directory, and
no configuration rollback file after the transaction. The installed
configuration is `root:nartctl`/`0640` with canonical
`system_u:object_r:etc_t:s0` labeling.

M5's effective Tailscale packet filter initially omitted Tower as an admitted
source, even though the direct encrypted peer path was healthy. The tailnet
policy now contains this least-privilege grant for the outbound Host session:

```json
{
	"src": ["100.78.55.86", "fd7a:115c:a1e0::693b:3757"],
	"dst": ["100.74.237.107", "fd7a:115c:a1e0::df3b:ed6f"],
	"ip": ["tcp:7443"]
}
```

After policy distribution, Tower connected to M5 on TCP `7443` and logged an
authenticated Controller session for pinned node
`nibEFqbuvF11CNTRL`. The local status handshake, inventory, capacity, storage,
KVM, Firecracker, and Jailer checks were ready. The only unavailable doctor
check remained the non-required `needs-owner-unlock` Git SSH identity.

### Tower enrollment revocation drill

The owner-facing revocation command is name-based:

```sh
nartctl host unenroll tower
```

The command uses M5's trusted loopback Controller API by default. It must return
Tower's existing immutable Host ID and Tailscale node ID with
`enrollmentState: "revoked"`. The Controller retains the reviewed record for
audit and exact re-enrollment, but any later Host handshake using that binding
must be rejected with reason `revoked`.

An already authenticated WebSocket is not the proof target: the contract says
unenrollment rejects later sessions. Force a new connection by restarting the
Controller or Tower Host service, then require the new handshake to fail. Do
not remove Tower from Tailscale or revoke its 1Password identity during this
routine drill; those additional actions are reserved for a genuinely lost or
stolen machine.

Restore only the exact reviewed binding:

```sh
nartctl host enroll \
  --id bcb79378-96ae-4ad0-a7b7-2801e234b6c4 \
  --name tower \
  --tailscale-node-id ntj8rNnjLK11CNTRL \
  --platform linux-amd64-firecracker-v1
```

The restored response must report `enrollmentState: "enrolled"`, after which
Tower's retry loop must establish a new authenticated session. Re-enrollment
with a different Host ID, friendly name, Tailscale stable node ID, or platform
must remain a conflict rather than silently rebinding the record.

Stolen-node rejection is a separate identity proof. A HostHello claiming
Tower's Host ID and stable node ID is rejected when LocalAPI `WhoIs` identifies
the actual connecting peer as another Tailscale node. The deterministic
Controller handshake test covers that exact boundary without weakening the
tailnet grant or modifying Tower.

The Phase 1 live drill completed against Tower's retained Host process PID
`37052`. `nartctl host unenroll tower` returned the original Host ID, stable
Tailscale node ID, platform, and `enrollmentState: "revoked"`; the record kept
its original creation time and received revocation update time
`2026-08-05T03:29:29.254Z`. After the Controller restarted, Tower's fresh
handshakes received no `ControllerHello` and backed off from one second to the
30-second retry cap.

Exact re-enrollment preserved the original binding and creation time, changed
the state back to `enrolled` at `2026-08-05T03:31:42.434Z`, and did not restart
the Tower service or replace its Host process. On its next retry Tower
authenticated Controller node `nibEFqbuvF11CNTRL` with new incarnation
`cda54a90-2a67-43fc-b9ed-ea9003a8228c`.

The separate live stolen-node probe originated on M5 but sent a complete
HostHello containing Tower's real Host ID and claimed stable node ID. The
WebSocket opened, received no Controller message, and closed with code `1005`;
the bounded probe reported `result: "rejected"` and exited `0`. The matching
deterministic handshake test verifies the Controller's internal rejection
reason is `wrong-tailnet-node`. Together these results prove that possession of
Tower's public identifiers cannot substitute for the connecting peer identity
returned by Tailscale LocalAPI `WhoIs`.

### Phase 1 Host readiness candidate

Before release or activation, stage the candidate Host binary and public Host
configuration in a unique `/tmp/nartctl-readiness.XXXXXX` directory. Make the
directory traversable and the binary executable, then verify both transferred
files. Tower's validated candidate values were:

| Staged file | SHA-256 |
| --- | --- |
| `nartctl-host-linux-amd64` | `b7e6e9cf980bf5e3fb7aa25716eb2ab7a6055584da8f30297b39bfdc5a13448c` |
| `host.yaml` | `2f074f609d21826c49b89af0d93818f09f077bcc89681286616d179c722ccdee` |

Run both diagnostics as the eventual `nartctl` service identity against the
staged configuration:

```sh
sudo -u nartctl \
  /tmp/nartctl-readiness.XXXXXX/nartctl-host-linux-amd64 \
  inventory \
  --config /tmp/nartctl-readiness.XXXXXX/host.yaml \
  --json

sudo -u nartctl \
  /tmp/nartctl-readiness.XXXXXX/nartctl-host-linux-amd64 \
  doctor \
  --config /tmp/nartctl-readiness.XXXXXX/host.yaml \
  --json
```

Tower's live inventory passed with core `ready: true`: the 3-VM capacity policy,
storage, KVM read/write access, Firecracker `1.15.1`, and Jailer `1.15.1` were
all ready. The checkpoint observed `16686837760` total memory bytes,
`13149138944` available memory bytes, and `208485486592` free filesystem bytes.
Inventory exited `0`.

The configured owner SSH agent was unavailable to the `nartctl` service
identity, so Git readiness truthfully reported the expected
`needs-owner-unlock` condition. Because Git identity is not required for core
Host operation, inventory remained ready. The stricter doctor result was
`healthy: false` and exited `1`, with every required check ready and only the
non-required `git-ssh-identity` check unavailable. This is the approved Phase 1
owner-present state, not a Firecracker Host failure.

Successful staging diagnostics do not authorize installing the temporary
candidate as production. Publish and verify an immutable nartctl release, then
install the matching release assets and production configuration through the
approved helper.

### First production WorkOrder release order (protocol 7)

The first WorkOrder must use one coherent release identity from Controller to
Guest. Do not reuse an older prepared/base image after changing the Host or
Guest protocol: the installed Host, loaded image builder, kernel, Guest binary,
Environment revision, and generated base-image manifest must all name the same
immutable release and commit.

The release and live proof order is:

1. Merge a green commit and publish the immutable minor release.
2. Install that exact release on M5 and Tower. Installing M5 changes the stable
   launchers but does not start a second Controller. Installing Tower may leave
   it waiting while the old Controller still speaks the prior protocol.
3. Stop the old Controller process and start the newly installed
   `nartctl-controller` once. Confirm `/health` and Tower's authenticated
   reconnect before submitting mutable work.
4. Register the release-matching Environment revision, request a fresh base
   image on Tower, and wait for `status: "succeeded"`.
5. Submit one strict credentialless WorkOrder file using that successful build
   ID. Poll the returned WorkOrder ID until its execution is terminal.
6. On Tower, prove `accepted-work.json`, `runner.json`, the standalone disk,
   and `work-order-result.json` are private durable files; prove one retained
   Firecracker process belongs to the successful Sandbox. Re-read the same
   WorkOrder after a Controller restart and require exact terminal replay rather
   than a second command or VM launch.

For the planned protocol-7 release, install and register the reviewed revision:

`v0.10.0` predates the protocol-7 WorkOrder slice. `v0.11.0` is the first
WorkOrder release, and `v0.11.1` adds the exact-source release-recovery guard.
Release recovery now requires the draft source to equal the dispatch's selected
`main` commit. Use `v0.11.1` for this proof.

```sh
NARTCTL_GITHUB_TOKEN="$(op read 'op://Chau Personal/nartc GitHub PAT/api_pat')" \
  mise run install:m5 -- v0.11.1

NARTCTL_GITHUB_TOKEN="$(op read 'op://Chau Personal/nartc GitHub PAT/api_pat')" \
  mise run install:host -- tower v0.11.1

nartctl environment register \
  /Users/nartc/code/github/nartc/nartctl/deploy/environments/debian-13-slim-v0.11.1.json

nartctl image build \
  --environment-revision-id a84ffcef-3680-4c68-af68-0ce388c5b2e6 \
  --host tower \
  --disk-gib 4 \
  --vcpus 2 \
  --memory-mib 2048

nartctl image get <build-id>
```

Create the first request outside the repository so no runtime ID becomes
tracked. Replace `<successful-build-id>` only after the fresh build succeeds:

```sh
first_work_request="$(mktemp /tmp/nartctl-first-work.XXXXXX)"

jq -n \
  --arg buildId '<successful-build-id>' \
  --arg repositorySshUrl "$(git remote get-url origin)" \
  --arg baseCommit "$(git rev-parse HEAD)" \
  '{
    baseImageBuildId: $buildId,
    instruction: "Prove the first production WorkOrder path",
    context: "Credentialless infrastructure proof before repository materialization and Pi",
    repositorySshUrl: $repositorySshUrl,
    baseCommit: $baseCommit,
    command: {
      argv: [
        "/bin/sh",
        "-c",
        "printf \"nartctl-first-work-order\\n\" > /workspace/.nartctl-first-work-order && /usr/bin/sync -f /workspace/.nartctl-first-work-order && cat /workspace/.nartctl-first-work-order"
      ],
      workingDirectory: "/workspace",
      environment: {},
      timeoutSeconds: 30,
      maxOutputBytes: 65536
    }
  }' > "$first_work_request"

nartctl work submit "$first_work_request"
nartctl work get <work-order-id>
```

Acceptance requires a `succeeded` execution, one Guest boot ID, exit code zero,
no timeout or truncation, and stdout decoding to
`nartctl-first-work-order\n`. This is the production WorkOrder ownership and VM
path, but not yet a coding-agent run: repository materialization, Host SSH
relay, Template Init/readiness, Pi/HarnessSession, previews, and follow-ups are
the next slices.

#### Observed v0.11.1 first-WorkOrder proof

The production proof completed on 2026-08-07/08 with release `v0.11.1`, commit
`f2030dd95412e4f01ffa68d9fd0485e9df9926fd`, and protocol 7:

- fresh base-image build `9da7e3d9-968b-4f6e-9aa8-cdbac0752eae`
  published base image
  `961c961d73e631a23a24727b2571a57d0812b70b54733f4d6419fde4674d9340`;
- WorkOrder `7ca09054-d94f-40be-bbff-f9f55462a201` was atomically placed on
  Tower as Sandbox `6d5a5dd7-c9cd-43f2-896e-fb485d4be746`;
- Guest boot `c3166fcb-ccf0-4d2b-a624-a98736e80eef` ran the bounded command,
  returned exit code zero without timeout or truncation, and returned stdout
  `nartctl-first-work-order\n`;
- `accepted-work.json`, `runner.json`, the 4 GiB `disk.raw`,
  `work-order-result.json`, Firecracker `state.json`, and `console.log` were
  private mode `0600` files owned by `nartctl:nartctl`;
- the successful Sandbox remained running as one Firecracker process, and its
  Guest console was readable from the Host-owned `console.log`;
- after restarting only the Controller, Tower authenticated the new Controller
  incarnation and replayed the same terminal WorkOrder without creating a new
  attempt, epoch, Guest boot, command execution, or VM; and
- the result remained byte-for-byte unchanged at SHA-256
  `e585b0254704d64814b31cf110a9ea795de2d48809243a0328ff4845a2774ad0`,
  mtime epoch `1786147747`, and size `1319`, while the retained Firecracker PID
  remained `233893`.

### Exact repository materialization proof (protocol 9)

The next WorkOrder proof advances from a credentialless command in an empty
workspace to a verified exact checkout. Use one matched protocol-9 release for
M5, Tower, Guest, image builder, and a fresh Git-capable base image. The current
`debian:13-slim` image is not sufficient because it intentionally contains no
Git. This proof is still networkless and does not require Tower's 1Password
agent to be unlocked.

The current matched fixture is
`deploy/environments/buildpack-deps-trixie-scm-v0.12.4.json`. It advances the
same Environment to revision 4 and names the protocol-9 Guest from the installed
`v0.12.4` release. It pins Docker's official Linux AMD64
`buildpack-deps:trixie-scm` manifest to
`sha256:8f6dd7e896309988842cae236958aa8b132a68a8277a1fcb250a3644d54947c5`;
the mutable tag is documentation only and is never sent to the Host.

The revision-2 `v0.12.2` request
`e0459fa8-656f-4b85-ab64-08fc661d890e` was accepted while Tower was offline
after an unclean reboot. When the Host returned, it reconciled the durable
request before the independently managed rootless Docker service had published
`/run/user/967/docker.sock`, so the build terminally failed at the exact-image
pull boundary. Keep that result as immutable failure evidence; do not retry its
build ID or reuse its older Guest revision. Release `v0.12.3`, commit
`fbeaab26283f09c7493e9c869f348ed98a997ad2`, adds a bounded 30-second startup
stabilization window before the Host publishes readiness or accepts reconciled
work.

Revision 3 then produced uncached base-image build
`55b66361-4cc2-44ea-b1ae-4f7cec1078e1`, base-image ID
`f7a05881022ac5308bd4197b38f2426c254e6e13bfb93ae0252e579e4e8ffb24`, and
disk digest
`sha256:210cd1f97b690859df598a50f3220eaae37be93a7350a712db06c9e83a094869`.
WorkOrder `43aaf162-5b8f-4e25-bd19-a22e57229df7` proved the bundle transport and
VM boot, then failed before checkout because the kernel-launched Guest PID 1 had
no inherited `PATH` and tried to resolve a bare `git` executable name. Release
`v0.12.4` uses the image-contract path `/usr/bin/git`; its regression test runs
the exact command with no `PATH` entry.

Register the matched revision and request a fresh build:

```sh
nartctl environment register \
  /Users/nartc/code/github/nartc/nartctl/deploy/environments/buildpack-deps-trixie-scm-v0.12.4.json

nartctl image build \
  --environment-revision-id 306451b1-c0a9-4e02-846e-412a630b272d \
  --host tower \
  --disk-gib 4 \
  --vcpus 2 \
  --memory-mib 2048
```

From the repository root on M5, create the bundle and request together in an
untracked temporary directory. Replace `<successful-git-image-build-id>` only
after the matched base-image build succeeds:

```sh
repository_work_order_dir="$(mktemp -d /tmp/nartctl-repository-work.XXXXXX)"
repository_base_commit="$(git rev-parse HEAD)"

git bundle create \
  "$repository_work_order_dir/repository.bundle" \
  HEAD

git bundle verify "$repository_work_order_dir/repository.bundle"

jq -n \
  --arg buildId '<successful-git-image-build-id>' \
  --arg repositorySshUrl "$(git remote get-url origin)" \
  --arg baseCommit "$repository_base_commit" \
  '{
    baseImageBuildId: $buildId,
    instruction: "Materialize the exact repository and prove its identity",
    context: "Networkless bounded Git-bundle proof before Host SSH relay and Pi",
    repositorySshUrl: $repositorySshUrl,
    baseCommit: $baseCommit,
    repositoryBundlePath: "repository.bundle",
    command: {
      argv: [
        "/bin/sh",
        "-c",
        "git rev-parse HEAD && git remote get-url origin && test -f .nartctl/repository.json"
      ],
      workingDirectory: "/workspace",
      environment: {},
      timeoutSeconds: 30,
      maxOutputBytes: 65536
    }
  }' > "$repository_work_order_dir/request.json"

nartctl work submit "$repository_work_order_dir/request.json"
nartctl work get <work-order-id>
```

Acceptance requires the returned repository evidence to match the submitted SSH
origin, base commit, bundle digest and byte size, with no bundle body in the API
response. The command must exit zero and print the exact base commit followed by
the original SSH remote. On Tower, `accepted-work.json` must contain the same
materialization observation, the retained checkout must contain the private
`.nartctl/repository.json` marker, and replay must not create a second VM,
materialize again, or reset writable changes.

#### Observed v0.12.4 exact repository proof

The production proof completed on 2026-08-09 with release `v0.12.4`, commit
`33261dce1a5398932dffc9c55e13d595f18eb90f`, and protocol 9:

- Environment revision 4 `306451b1-c0a9-4e02-846e-412a630b272d` produced
  uncached build `aa00850e-642e-48cc-b168-c8afadf4c3ed`, base-image ID
  `ab2c516699ca123ea415034777449c9bc4978b6aaff217031cff14e6b17f6585`,
  and disk digest
  `sha256:bb4d2d49a42ce368f3a280d55c2d514f6d653b05f479d7031ef99ad23c696fb9`.
- WorkOrder `2791719f-4abc-447d-8359-8d581040655f` placed Sandbox
  `8a6bba35-bfa1-40f4-999f-a03f57ba35c4` on Tower. Guest boot
  `6fbced94-81f1-42ee-afa4-9306db3bb129` verified and materialized the
  745957-byte bundle with SHA-256
  `c94b247ed87d18336857a49b5cb9a9ede4a8bda43ecac9fed9a66b439918413b`.
- The bounded command returned the exact base commit followed by
  `git@github.com:nartc/nartctl.git`, exited zero, did not time out, and did not
  truncate output.
- Tower's private `accepted-work.json` and `work-order-result.json` were regular
  mode `0600` files owned by `nartctl:nartctl` with the expected SELinux label.
  Both carried the same repository observation exposed by the Controller.
- Before Controller restart, the result had SHA-256
  `2ad75071d081a2ed3641079d5e592680054cd2c6b6f2475e47f0b834d8814093`,
  mtime epoch `1786285686`, size `996524`, and Firecracker PID `809423`.
- After Controller incarnation `5dd4fe10-4a51-49e9-98af-a7f1c9ca8161`
  connected, the WorkOrder replayed as succeeded with the same Guest boot ID,
  repository evidence, command result, result hash, mtime, size, and Firecracker
  PID. No second materialization, workload execution, or VM occurred.

### Filtered Tower owner-agent bridge

The exact repository proof above deliberately needed no network or SSH
signature. Before a retained Sandbox may fetch or push through Tower's GitHub
identity, install the reviewed two-unit boundary and a Host release containing
`owner-agent-bridge` mode. This remains a distinct prerequisite from the
subject-scoped Host-to-Guest relay: first prove the physical Host service can
see exactly one filtered signer without gaining access to the raw 1Password
socket.

The reviewed files are:

- `deploy/systemd/nartctl-owner-agent-bridge.service`, which runs as
  `nartctower:nartctl`, creates the group-restricted runtime directory, and
  reads the owner-only 1Password socket through a read-only home view; and
- `deploy/systemd/nartctl-host.service`, which wants and starts after the
  bridge, remains unable to traverse `/home`, and continues running when the
  optional owner identity needs unlock.

After installing the matching release on M5 and Tower, stage both reviewed
units from the repository root on M5. Do not start the bridge against an older
Host binary that lacks the subcommand:

```sh
owner_agent_unit_stage="$(
  ssh tower 'mktemp -d /tmp/nartctl-owner-agent-unit.XXXXXX'
)"

scp \
  deploy/systemd/nartctl-owner-agent-bridge.service \
  deploy/systemd/nartctl-host.service \
  "tower:$owner_agent_unit_stage/"

shasum -a 256 \
  deploy/systemd/nartctl-owner-agent-bridge.service \
  deploy/systemd/nartctl-host.service
```

In the existing Tower SSH pane, substitute the printed staging directory and
the two M5 digests. Install only after both checks pass:

```sh
owner_agent_unit_stage='<printed-staging-directory>'
owner_agent_bridge_sha='<printed-bridge-unit-sha256>'
host_unit_sha='<printed-host-unit-sha256>'

printf '%s  %s\n' \
  "$owner_agent_bridge_sha" \
  "$owner_agent_unit_stage/nartctl-owner-agent-bridge.service" |
  sha256sum --check --strict

printf '%s  %s\n' \
  "$host_unit_sha" \
  "$owner_agent_unit_stage/nartctl-host.service" |
  sha256sum --check --strict

sudo install -o root -g root -m 0644 \
  "$owner_agent_unit_stage/nartctl-owner-agent-bridge.service" \
  /etc/systemd/system/nartctl-owner-agent-bridge.service

sudo install -o root -g root -m 0644 \
  "$owner_agent_unit_stage/nartctl-host.service" \
  /etc/systemd/system/nartctl-host.service

sudo restorecon -Fv \
  /etc/systemd/system/nartctl-owner-agent-bridge.service \
  /etc/systemd/system/nartctl-host.service

sudo systemctl daemon-reload
sudo systemctl enable --now nartctl-owner-agent-bridge.service
sudo systemctl restart nartctl-host.service
```

The bridge is allowed to be active while 1Password is locked: its stable socket
exists, but identity requests fail closed. After logging into Tower's desktop,
unlocking 1Password, and authorizing the bridge process, prove the exact
boundary from the existing Tower SSH pane:

```sh
systemctl show nartctl-owner-agent-bridge.service \
  --property=LoadState \
  --property=ActiveState \
  --property=SubState \
  --property=MainPID

namei -l /run/nartctl-owner-agent/tower-github.sock
ls -lZ /run/nartctl-owner-agent/tower-github.sock

sudo -u nartctl env \
  SSH_AUTH_SOCK=/run/nartctl-owner-agent/tower-github.sock \
  ssh-add -l -E sha256

sudo -u nartctl /usr/local/bin/nartctl-host inventory --json |
  jq '.gitSshIdentity'
```

Acceptance requires one and only one exposed identity with fingerprint
`SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0`, socket ownership
`nartctower:nartctl` and mode `0660`, and Host inventory readiness `ready` for
`tower-github`. The raw `/home/nartctower/.1password/agent.sock` remains
owner-only and inaccessible to `nartctl`. Locking 1Password must change only the
optional identity state to `needs-owner-unlock`; it must not stop the bridge,
Host service, Controller session, or credentialless Sandboxes.

#### Observed v0.12.5 filtered owner-agent proof

The production proof completed on 2026-08-09 with release `v0.12.5`, commit
`bf69d1be22624486e9561f53e8e5abc53fe6a641`, and protocol 9:

- `nartctl-owner-agent-bridge.service` and `nartctl-host.service` were both
  loaded, enabled, active, and running after the reviewed units were installed.
- The stable socket was labeled `system_u:object_r:var_run_t:s0`, owned by
  `nartctower:nartctl`, and mode `0660` at
  `/run/nartctl-owner-agent/tower-github.sock`.
- With the Tower desktop agent unavailable, the bridge remained active, the
  raw owner socket refused connections, the filtered socket failed closed, and
  Host inventory reported `needs-owner-unlock`. The main Host unit retained
  `InaccessiblePaths=/home /root` and could not use the raw owner socket.
- After the owner logged into Tower's desktop and unlocked 1Password, the
  existing bridge recovered without a service restart. Both the raw owner view
  and filtered service view reported the pinned ED25519 identity
  `SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0`.
- The filtered request ran as `nartctl`, returned exactly the configured Tower
  identity, and Host inventory changed to `ready` with detail
  `pinned public identity is available from the configured agent`.

This proves the physical Host boundary only. The raw desktop socket is not a
Guest transport, and no Sandbox receives it directly. The next boundary is the
subject-scoped Host-to-Guest relay described in the architecture document.

### Observed v0.13.0 subject-scoped Guest signer proof

The production proof completed on 2026-08-09 with release `v0.13.0`, commit
`94de7d72b8bfb5635b95160dc4070259c42eab82`, and protocol 10:

- Environment revision 5 `7007479c-7fd6-4d46-b8ab-cc95f75d4c31` produced
  uncached build `dfd6069f-4ea0-468f-91cf-39e64ac679d7`, base-image ID
  `c34802fe1448340fd015257f02842efb376256ca5c06f1cb5cb2f43cf242e290`,
  and disk digest
  `sha256:70269f2b731353569a5d159071c5472501f680ea3539aee8b909b0f4b57bca86`.
- WorkOrder `689cf4cc-4886-4bdc-aa92-f50ec4e1318d` placed Sandbox
  `10726335-14b0-41ea-bfab-b2813e59f905` on Tower and materialized the exact
  771187-byte repository bundle at the release commit.
- Guest boot `4362e9f4-1c19-44b2-a25b-00849810e47e` saw only
  `/run/nartctl/ssh-agent.sock`, listed exactly the pinned `tower-github`
  identity, and confirmed fingerprint
  `SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0`.
- The Guest asked that identity to sign a namespaced proof payload. The private
  key remained in 1Password on Tower. The Guest then verified the ED25519
  signature locally and returned `relay-proof=verified` with exit zero and no
  timeout or output truncation.

The first attempt exposed a transport usability defect rather than an identity
or isolation failure. Public-key listing crossed both relays, but the Host's
fixed 15-second relay timeout expired while the owner approval was pending and
OpenSSH reported the protocol-level failure as `agent refused operation`.
Direct signing through both the raw 1Password socket and the filtered bridge
succeeded. A warm retry then completed through the VM. The relay now inherits
the WorkOrder command deadline and uses a two-minute fallback only when its
caller has no deadline.

1Password authorization is not per WorkOrder. Under its default per-key,
per-application policy, the stable bridge process can reuse an approved key
until 1Password locks or quits, the configured authorization duration expires,
or the bridge session ends. Credentialless work never asks the signer. A
suppressed background approval may appear as `SSH request waiting` in Tower's
1Password system-tray menu.

### Observed v0.13.1 approval-deadline proof

The matched production proof completed on 2026-08-12 with release `v0.13.1`,
commit `63ea99bf980114ed061f00edcf5100f55584a453`, and protocol 10:

- Environment revision 6 `5b635cec-3f72-444a-ab23-aa82f2197c16` produced
  uncached build `8c873245-688b-42e5-8c04-e5a7ebc44f09`, base-image ID
  `41f9ca77db448f82414549c0046e0fe2bb7d4374c6f1284b33eb012e6eb96962`,
  and disk digest
  `sha256:d28e65e65029c4b69cc18533fe845a5299d2c359122c3c901976553b0cc5a3e5`.
- WorkOrder `359275bb-2b20-4734-b1f2-4a64ece4e74e` placed Sandbox
  `5cf7cb0e-e2db-437b-94b1-16828c9d48a8` on Tower and materialized the exact
  773799-byte repository bundle at the release commit.
- Guest boot `fb5a4a1b-c354-4b3d-9ec2-bdde0961f0b5` listed exactly the pinned
  `tower-github` identity, asked it to sign the `nartctl.agent-relay`
  namespaced payload, verified the ED25519 signature locally, and returned
  `relay-proof=verified`.
- The immediately preceding matched v0.13.1 attempt remained bounded for about
  79 seconds and returned `agent refused operation` with `timedOut: false`,
  directly proving that the old fixed 15-second relay cutoff no longer ended
  the signing request. The successful retry completed in about 28 seconds with
  exit zero, no timeout, and no output truncation. WorkOrder evidence does not
  reveal whether 1Password displayed an approval or reused a current
  authorization; that policy remains owned by 1Password.

The live sequence also proved why an immutable WorkOrder must use a base image
matched to the active Host release. A mistakenly submitted v0.13.0 launch could
not be accepted by the v0.13.1 Host and remained queued until the matching
v0.13.0 Host was temporarily restored. After acceptance it failed terminally
when the old relay received `agent refused operation`. The Sandbox was
discarded through Controller desired state before v0.13.1 was restored and the
matched proof above was submitted. A launch-specific image-identity rejection
is now durably accepted as a failed ownership graph and terminal WorkOrder
observation before any capacity, disk, Guest listener, or Firecracker mutation.
The exact bounded failure replays from `work-order-result.json`; it no longer
tears down the complete Host session or leaves the WorkOrder queued. Unexpected
Host storage and runtime faults still fail the reconciliation session closed
instead of being misclassified as workload failure.

Manual attention to Tower is acceptable for this development qualification,
but it is not the final operator experience. Owner-present signing that cannot
proceed must surface as a Controller-visible approval condition with the Host,
identity, bounded deadline, and resume behavior, rather than appearing as an
opaque pending WorkOrder or late command failure. The product may notify the
owner and resume after approval, while 1Password remains the authority that
decides where and how approval occurs. A Host that must operate unattended uses
the already-defined dedicated `keyFile` mode on the encrypted Host instead of
weakening or bypassing the owner-present agent boundary.

### Firecracker private-network activation and qualification (protocol 11)

Protocol 11 activates the privileged network helper for production WorkOrders.
This is a two-part deployment: the immutable application release contains the
helper mode and unprivileged client, while the reviewed systemd units remain
separately versioned machine prerequisites. Install both reviewed unit files on
Tower before activating the matching application release. The helper may fail
against the older active binary until the release switch; its restart policy
then starts the helper from the new `/opt/nartctl/current` before the Host's
bounded readiness window expires.

From M5, stage the reviewed units without changing the repository working
directory:

```sh
network_unit_stage="$(ssh tower 'mktemp -d /tmp/nartctl-network-unit.XXXXXX')"

scp \
  deploy/systemd/nartctl-network-helper.service \
  deploy/systemd/nartctl-host.service \
  "tower:$network_unit_stage/"

shasum -a 256 \
  deploy/systemd/nartctl-network-helper.service \
  deploy/systemd/nartctl-host.service
```

In the existing Tower SSH pane, substitute the printed staging directory and
the two M5 digests. Verify both files, install them atomically, and reload
systemd:

```sh
network_unit_stage='<printed-staging-directory>'
network_helper_unit_sha='<printed-helper-unit-sha256>'
host_unit_sha='<printed-host-unit-sha256>'

printf '%s  %s\n' \
  "$network_helper_unit_sha" \
  "$network_unit_stage/nartctl-network-helper.service" |
  sha256sum --check --strict

printf '%s  %s\n' \
  "$host_unit_sha" \
  "$network_unit_stage/nartctl-host.service" |
  sha256sum --check --strict

sudo install -o root -g root -m 0644 \
  "$network_unit_stage/nartctl-network-helper.service" \
  /etc/systemd/system/nartctl-network-helper.service

sudo install -o root -g root -m 0644 \
  "$network_unit_stage/nartctl-host.service" \
  /etc/systemd/system/nartctl-host.service

sudo restorecon -Fv \
  /etc/systemd/system/nartctl-network-helper.service \
  /etc/systemd/system/nartctl-host.service

sudo systemctl daemon-reload
sudo systemctl enable nartctl-network-helper.service
```

After the matching release is active, acceptance requires both services to be
running, the Host to have no TUN device allowance or network capability, and
the helper to answer its closed probe:

```sh
systemctl show nartctl-network-helper.service \
  --property=LoadState \
  --property=ActiveState \
  --property=SubState \
  --property=MainPID

systemctl show nartctl-host.service \
  --property=DeviceAllow \
  --property=AmbientCapabilities \
  --property=CapabilityBoundingSet

sudo -u nartctl /usr/local/bin/nartctl-host network-status --json
sudo -u nartctl /usr/local/bin/nartctl-host doctor --json |
  jq '.checks[] | select(.name == "network-helper")'
```

Service readiness proves only that the privilege boundary is reachable. It is
not network-isolation evidence. Before the live qualification, run controlled
HTTP canaries on the physical Host, default router, another LAN address, a
tailnet address, and a peer Guest address. Each endpoint must use the exact path
`/nartctl-network-canary`, must be reachable from an authorized trusted path,
and must remain running for the whole WorkOrder. A refused connection does not
prove policy if no listener existed.

Create a fresh private directory and generate one repeatable WorkOrder from the
repository root on M5. Repeat `--denied-url` for every independently verified
canary; literal IPv4 addresses and explicit ports are required:

```sh
network_qualification_dir="$(mktemp -d /tmp/nartctl-network-qualification.XXXXXX)"

node tooling/network/qualification.mjs \
  --base-image-build-id <matching-successful-build-id> \
  --output-directory "$network_qualification_dir" \
  --denied-url http://<physical-host-ip>:<port>/nartctl-network-canary \
  --denied-url http://<router-ip>:<port>/nartctl-network-canary \
  --denied-url http://<lan-ip>:<port>/nartctl-network-canary \
  --denied-url http://<tailnet-ip>:<port>/nartctl-network-canary \
  --denied-url http://<peer-guest-ip>:<port>/nartctl-network-canary

nartctl work submit "$network_qualification_dir/request.json"
nartctl work get <work-order-id>
```

The generated Guest command fails closed if its required tools are absent. A
successful result must contain `dns=verified`, `github-ssh=verified`, and
`denied-endpoints=verified`, with exit zero, no timeout, and no truncation. DNS
and `git ls-remote` prove allowed IPv4 egress through the pinned GitHub SSH
identity. Every controlled canary must remain unreachable from the Guest.
Retain the request, WorkOrder result, Host journal, helper journal, and nftables
snapshot as the qualification evidence. Until that exact live matrix succeeds,
report `privateNetworkIsolation: unproven`; checked-in tests and a ready helper
are necessary prerequisites, not substitutes for the proof.

On macOS, the six `X` characters in an explicit `mktemp` template must terminate
the template. A suffix such as `.XXXXXX.json` can remain literal; the reviewed
command above deliberately uses `.XXXXXX` with no suffix.

### Retained Guest protocol recovery (protocol 9)

The `v0.12.0` live install exposed a release-boundary bug: Tower could start and
authenticate, but its Host session immediately reconnected because the retained
protocol-7 WorkOrder Sandbox could not be decoded as a protocol-8 recovery
envelope. One incompatible retained VM aborted the complete inventory snapshot.
Do not remove `/var/lib/nartctl/sandboxes/*` manually to recover from this class
of failure.

Protocol 9 turns a structurally valid older Guest into bounded recovery
evidence. After installing a matched release, inspect it from M5:

```sh
nartctl recovery get tower
```

The Host remains synchronized and the affected recovery plan reports
`condition: "needs-guest-upgrade"` with the retained Guest protocol. Retain the
Sandbox when its disk still matters. To discard a terminal WorkOrder Sandbox,
use the Controller-owned action:

```sh
nartctl sandbox discard <sandbox-id>
```

The Controller advances that exact Sandbox to `desiredState: "destroyed"`.
Tower then closes the Guest session, stops the exact Firecracker process,
removes only that Sandbox's durable and runtime directories, releases its
capacity, and reports `observedLifecycle: "destroyed"`. Repeating the command
or reconciliation is safe. Active `pending` or `running` attempts are rejected;
this is not a general cancellation command.

The bounded root helper also runs candidate-protocol inventory before it loads
the image builder, publishes the application release, switches `current`, or
restarts systemd. A valid older Guest produces an installer warning and is
resolved through the recovery command above. Corrupt, irregular, or
identity-mismatched metadata blocks installation before any activation boundary.
When this helper behavior first lands, upgrade the helper with the existing
digest-verified atomic helper procedure before installing the matched Host
release. Future protocol bumps reuse this preflight and must not rediscover the
failure only after systemd restart.

#### Observed protocol-9 quarantine and discard proof

The live protocol-9 recovery proof completed on 2026-08-08 across two patch
releases. Release `v0.12.1`, commit
`3cd9ab8f1157dde9de23917104455d120f9ee574`, first established the quarantine
boundary. Before installing it, the reviewed helper was upgraded atomically to
SHA-256
`f60df8047d62dce71fa34fd65dd0445f7a500881cb8a11070049100f7f937fd5`.
The prior helper remained available as
`/usr/local/libexec/nartctl-install-host.schema-v5-c8a58da9` with SHA-256
`c8a58da99a04c7bd202670aa66c6129ae9975113042573af2233175c451fe702`.
The sudo boundary still allowed only the installer helper: an empty staging
directory failed at the missing manifest, while unrelated non-interactive sudo
still required a password.

The `v0.12.1` candidate preflight warned, without mutating the retained disk,
that Sandbox `6d5a5dd7-c9cd-43f2-896e-fb485d4be746` contained Guest protocol 7.
After Controller incarnation `cc5b44da-f7c2-4c59-9b3e-dce31d764d72`
connected, Tower remained `synchronized`; inventory classified the Sandbox as
`recoveryState: "incompatible"`, and its recovery plan was blocked with
`condition: "needs-guest-upgrade"`.

The first discard request also exposed a Controller acknowledgement race. The
Controller had authoritatively advanced the Sandbox to `destroyed` revision 2,
while Tower's next inventory correctly reported the last state it had accepted:
`running` revision 1. Treating those Controller-owned fields as immutable Host
identity caused the Controller to close each session. Release `v0.12.2`, commit
`1905a41767552117c81f068dfe8c9916eccc8073`, fixes that boundary and includes a
regression test: a Host may trail the Controller's desired revision, but it may
not claim a newer revision or conflict at the same revision. A stale Host
snapshot also cannot regress `observedLifecycle: "destroying"`.

The matched `v0.12.2` install used image-builder ID
`sha256:a2592ff56ad6b848bb2c80dcdcf401e29607d0b81ffde8102e0b6b4ace7e221c`.
Tower started Host PID `297281` at protocol 9, and Controller incarnation
`73502e69-df03-4d10-aa0b-0e4e0c69484e` completed synchronization. The pending
discard then converged to `desiredState: "destroyed"`, desired revision 2, and
`observedLifecycle: "destroyed"`. The exact Firecracker process was absent, as
were both:

- `/var/lib/nartctl/sandboxes/6d5a5dd7-c9cd-43f2-896e-fb485d4be746`
- `/var/lib/nartctl/runtime/sandboxes/6d5a5dd7-c9cd-43f2-896e-fb485d4be746`

`nartctl recovery get` describes the connection-time resynchronization snapshot.
After a desired-state action reconciles on the same session, use
`nartctl work get <work-order-id>` for the current Controller-owned Sandbox
lifecycle and exact Host path/process checks for destructive cleanup evidence;
do not interpret the preserved initial inventory as a failed same-session
reconciliation.

This exact bootstrap is the Phase 1 Tower path: Linux AMD64, systemd, KVM, and
Fedora with SELinux enforcing. Some underlying conventions also exist on other
Linux distributions, but they are not currently a tested or promised Host
target. M2 is a separate Darwin ARM64 Host path using launchd and vfkit; it
reuses the verified-release and SSH administration concepts, not Tower's Linux
binary, systemd unit, KVM setup, or SELinux procedure.

## References

- [Tailscale MagicDNS](https://tailscale.com/docs/features/magicdns)
- [Tailscale grants](https://tailscale.com/docs/features/access-control/grants)
- [Tailscale grants syntax](https://tailscale.com/docs/reference/syntax/grants)
- [SSH over Tailscale](https://tailscale.com/docs/reference/ssh-over-tailscale)
- [1Password SSH agent](https://www.1password.dev/ssh/agent)
- [1Password SSH agent advanced configuration](https://www.1password.dev/ssh/agent/advanced)
