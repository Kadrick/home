/** 테스트용 Cache Storage. 서비스 워커와 공유 파일 꺼내기 테스트에서 씁니다. */
export class FakeCache {
  readonly entries = new Map<string, Response>()

  private key(req: RequestInfo | URL) {
    const url = typeof req === 'string' ? req : req instanceof URL ? req.href : req.url
    return new URL(url, 'https://home.test').href
  }

  async put(req: RequestInfo | URL, res: Response) {
    this.entries.set(this.key(req), res)
  }

  async match(req: RequestInfo | URL) {
    return this.entries.get(this.key(req))?.clone()
  }

  async delete(req: RequestInfo | URL) {
    return this.entries.delete(this.key(req))
  }

  async keys() {
    return [...this.entries.keys()].map((url) => new Request(url))
  }
}

export class FakeCacheStorage {
  readonly stores = new Map<string, FakeCache>()

  async open(name: string) {
    let cache = this.stores.get(name)
    if (!cache) {
      cache = new FakeCache()
      this.stores.set(name, cache)
    }
    return cache
  }

  async has(name: string) {
    return this.stores.has(name)
  }

  async delete(name: string) {
    return this.stores.delete(name)
  }

  async keys() {
    return [...this.stores.keys()]
  }

  asCacheStorage() {
    return this as unknown as CacheStorage
  }
}
