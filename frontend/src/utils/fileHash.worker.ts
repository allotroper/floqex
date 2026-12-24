import { fileDigest } from './fileDigest'

// File is structured-cloned into the worker. Only materialize one slice at a
// time, regardless of the workspace's upload chunk size or the file size.
self.onmessage = async ({ data: file }: MessageEvent<File>) => {
  try {
    self.postMessage(await fileDigest(file))
  } catch {
    self.postMessage(null)
  }
}
