import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex } from '@noble/hashes/utils.js'

export async function fileDigest(file: File, signal?: AbortSignal) {
  signal?.throwIfAborted()
  const hash = sha256.create()
  const step = 1024 * 1024
  for (let offset = 0; offset < file.size; offset += step) {
    const bytes = await file.slice(offset, offset + step).arrayBuffer()
    signal?.throwIfAborted()
    hash.update(new Uint8Array(bytes))
  }
  return bytesToHex(hash.digest())
}
