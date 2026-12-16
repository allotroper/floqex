import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex } from '@noble/hashes/utils.js'

// File is structured-cloned into the worker. Only materialize one slice at a
// time, regardless of the workspace's upload chunk size or the file size.
self.onmessage = async ({ data: file }: MessageEvent<File>) => {
  try {
    const hash = sha256.create()
    const step = 1024 * 1024
    for (let offset = 0; offset < file.size; offset += step) {
      const bytes = await file.slice(offset, offset + step).arrayBuffer()
      hash.update(new Uint8Array(bytes))
    }
    self.postMessage(bytesToHex(hash.digest()))
  } catch {
    self.postMessage(null)
  }
}
