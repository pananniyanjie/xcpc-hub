import * as crypto from 'node:crypto'
import * as dgram from 'node:dgram'
import * as os from 'node:os'

export interface LabMachineIdentity {
  clientId: string
  machineFp: string
  primaryIp: string
  primaryMac: string
  subnetCidr: string
  adapterName: string
  hostname: string
}

// Virtual / cloned adapter OUI prefixes & name keywords common in university computer labs (VMware, VirtualBox, Hyper-V, VPN, WSL)
const VIRTUAL_MAC_PREFIXES = [
  '00:05:69', '00:0c:29', '00:1c:14', '00:50:56', // VMware
  '08:00:27', '0a:00:27',                         // VirtualBox
  '00:15:5d',                                     // Hyper-V / WSL
  '00:16:3e',                                     // Xen
  '52:54:00'                                      // QEMU/KVM
]

const VIRTUAL_ADAPTER_KEYWORDS = [
  'vmware', 'virtualbox', 'vbox', 'hyper-v', 'vethernet', 'wsl',
  'loopback', 'pseudo', 'tunnel', 'tap-', 'tun', 'bluetooth', 'zerotier', 'tailscale', 'clash'
]

export function isVirtualOrInvalidNic(name: string, mac: string, internal: boolean): boolean {
  if (internal) return true
  const normMac = (mac || '').trim().toLowerCase()
  if (!normMac || normMac === '00:00:00:00:00:00' || normMac === 'ff:ff:ff:ff:ff:ff') {
    return true
  }
  const lowerName = (name || '').toLowerCase()
  if (VIRTUAL_ADAPTER_KEYWORDS.some((kw) => lowerName.includes(kw))) {
    return true
  }
  if (VIRTUAL_MAC_PREFIXES.some((prefix) => normMac.startsWith(prefix))) {
    return true
  }
  return false
}

function computeSubnetCidr(ip: string, netmask: string): string {
  const ipParts = ip.split('.').map(Number)
  const maskParts = netmask.split('.').map(Number)
  if (ipParts.length !== 4 || maskParts.length !== 4) return ''
  const net = ipParts.map((octet, i) => octet & maskParts[i]).join('.')
  let bits = 0
  for (const m of maskParts) {
    bits += m.toString(2).split('1').length - 1
  }
  return `${net}/${bits}`
}

/**
 * Probes outbound UDP route toward the contest server (without sending packets)
 * to pinpoint the exact physical LAN IP used to reach the contest hub.
 */
async function probeOutboundLocalIp(serverUrl: string): Promise<string> {
  return new Promise((resolve) => {
    try {
      const u = new URL(serverUrl)
      const port = Number(u.port) || (u.protocol === 'https:' ? 443 : 80)
      const host = u.hostname === 'localhost' ? '127.0.0.1' : u.hostname
      if (host === '127.0.0.1' || host === '::1') {
        resolve('')
        return
      }
      const sock = dgram.createSocket('udp4')
      sock.connect(port, host, () => {
        try {
          const addr = sock.address()
          sock.close()
          resolve(typeof addr === 'object' ? addr.address : '')
        } catch {
          sock.close()
          resolve('')
        }
      })
      sock.on('error', () => {
        try { sock.close() } catch {}
        resolve('')
      })
    } catch {
      resolve('')
    }
  })
}

/**
 * Computes a deterministic, stateless machine identity tailored for university computer labs:
 * 1. Never relies on random files on C:\ (survives Deep Freeze / restore cards 100% identically).
 * 2. Filters out cloned virtual NICs (VMware/VirtualBox/WSL) that cause 60-PC mother-disk collisions.
 * 3. Binds physical NIC MAC + LAN IPv4 so every seat PC produces a unique, reboot-invariant fingerprint.
 */
export async function resolveLabMachineIdentity(
  serverUrl: string,
  interfacesOverride?: NodeJS.Dict<os.NetworkInterfaceInfo[]>
): Promise<LabMachineIdentity> {
  const outboundIp = await probeOutboundLocalIp(serverUrl)
  const ifaces = interfacesOverride || os.networkInterfaces()

  interface Candidate {
    name: string
    ip: string
    mac: string
    cidr: string
    score: number
  }
  const candidates: Candidate[] = []

  for (const [name, list] of Object.entries(ifaces)) {
    if (!list) continue
    for (const info of list) {
      if (info.family !== 'IPv4') continue
      const isVirt = isVirtualOrInvalidNic(name, info.mac, info.internal)
      let score = isVirt ? 1 : 50
      if (outboundIp && info.address === outboundIp) {
        score += 100 // Exact NIC routing to the contest server
      }
      if (info.address.startsWith('192.168.') || info.address.startsWith('10.') || info.address.startsWith('172.')) {
        score += 10
      }
      candidates.push({
        name,
        ip: info.address,
        mac: (info.mac || '').toLowerCase(),
        cidr: computeSubnetCidr(info.address, info.netmask || '255.255.255.0'),
        score
      })
    }
  }

  candidates.sort((a, b) => b.score - a.score)
  const best = candidates[0] || {
    name: 'fallback0',
    ip: outboundIp || '127.0.0.1',
    mac: '00:00:00:00:00:00',
    cidr: '127.0.0.0/8',
    score: 0
  }

  // Deterministic anchor: Physical MAC + LAN IP (unique across cloned mother-disks & invariant across restore-card reboots!)
  const anchorRaw = `xcpc-lab-v2|mac=${best.mac}|ip=${best.ip}`
  const hashHex = crypto.createHash('sha256').update(anchorRaw).digest('hex')
  const machineFp = `fp_${hashHex.slice(0, 16)}`
  const macCompact = best.mac.replace(/[^0-9a-f]/g, '')
  const ipLastOctet = best.ip.split('.').pop() || '0'
  const clientId = macCompact && macCompact !== '000000000000'
    ? `pc_${macCompact.slice(-6)}_${ipLastOctet}_${hashHex.slice(0, 4)}`
    : `pc_${os.hostname()}_${hashHex.slice(0, 6)}`

  return {
    clientId,
    machineFp,
    primaryIp: best.ip,
    primaryMac: best.mac,
    subnetCidr: best.cidr,
    adapterName: best.name,
    hostname: os.hostname()
  }
}
