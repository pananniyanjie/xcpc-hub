import * as crypto from 'node:crypto'

export interface SignedReleaseManifest {
  channel: string
  version: string
  artifact_sha256: string
  size_bytes: number
  download_url: string
  issued_at: string
  signature_hex: string
}

export interface UpdateVerificationResult {
  valid: boolean
  reason: string
}

function canonicalManifestPayload(m: Omit<SignedReleaseManifest, 'signature_hex'>): string {
  return [
    m.channel,
    m.version,
    m.artifact_sha256.toLowerCase(),
    String(m.size_bytes),
    m.download_url,
    m.issued_at
  ].join('|')
}

export function signReleaseManifest(
  manifest: Omit<SignedReleaseManifest, 'signature_hex'>,
  signingKey: string
): SignedReleaseManifest {
  const sig = crypto
    .createHmac('sha256', signingKey)
    .update(canonicalManifestPayload(manifest))
    .digest('hex')
  return { ...manifest, signature_hex: sig }
}

function compareSemver(a: string, b: string): number {
  const pa = a.replace(/^v/, '').split('.').map((n) => parseInt(n, 10) || 0)
  const pb = b.replace(/^v/, '').split('.').map((n) => parseInt(n, 10) || 0)
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const diff = (pa[i] || 0) - (pb[i] || 0)
    if (diff !== 0) return diff
  }
  return 0
}

/**
 * Verifies update manifest signature, anti-downgrade version constraint,
 * and downloaded payload SHA-256 + byte length before allowing installation.
 */
export function verifySignedUpdate(
  manifest: SignedReleaseManifest,
  payloadBytes: Buffer,
  currentVersion: string,
  signingKey: string
): UpdateVerificationResult {
  if (!signingKey) {
    return { valid: false, reason: 'missing_signing_key' }
  }
  if (!manifest.signature_hex || !/^[0-9a-f]{64}$/i.test(manifest.signature_hex)) {
    return { valid: false, reason: 'malformed_signature' }
  }

  const expectedSig = crypto
    .createHmac('sha256', signingKey)
    .update(canonicalManifestPayload(manifest))
    .digest('hex')

  const sigBuf = Buffer.from(manifest.signature_hex.toLowerCase(), 'hex')
  const expBuf = Buffer.from(expectedSig, 'hex')
  if (sigBuf.length !== expBuf.length || !crypto.timingSafeEqual(sigBuf, expBuf)) {
    return { valid: false, reason: 'invalid_manifest_signature' }
  }

  if (compareSemver(manifest.version, currentVersion) < 0) {
    return { valid: false, reason: 'downgrade_rejected' }
  }

  if (payloadBytes.length !== manifest.size_bytes) {
    return { valid: false, reason: 'size_mismatch' }
  }

  const actualSha = crypto.createHash('sha256').update(payloadBytes).digest('hex')
  if (actualSha.toLowerCase() !== manifest.artifact_sha256.toLowerCase()) {
    return { valid: false, reason: 'payload_sha256_mismatch' }
  }

  return { valid: true, reason: 'verified' }
}
