import {
  ApiError,
  type AiFile,
  type AiStatus,
  type AutotagStatus,
  type MediaApi,
  type ServerSetting,
  type ServerSettings,
  type ServerStatus,
} from './types'

const GB = 1024 ** 3

/** 목업 서버의 상태·설정. 저장한 값은 다시 시작해야 적용되는 것까지 흉내 냅니다. */
export function createMockServer(
  wait: (signal?: AbortSignal) => Promise<void>,
  totals: () => ServerStatus['media'],
): Pick<
  MediaApi,
  | 'serverStatus'
  | 'serverSettings'
  | 'saveServerSettings'
  | 'restartServer'
  | 'clearLogs'
  | 'autotagStatus'
  | 'reanalyzeAll'
  | 'trainAutotag'
  | 'aiStatus'
  | 'setupGpu'
  | 'aiFiles'
  | 'removeAiFiles'
> {
  let startedAt = Date.now() - 3 * 86_400_000 - 5 * 3_600_000
  let lastRestart: ServerStatus['lastRestart']
  const item = (s: Omit<ServerSetting, 'default' | 'fixed' | 'pending'>): ServerSetting => ({
    ...s,
    default: s.value,
    fixed: false,
    pending: false,
  })
  const items: ServerSetting[] = [
    item({ key: 'SERVER_PORT', kind: 'int', value: '8080', min: 1, max: 65535 }),
    item({ key: 'GALLERY_PORT', kind: 'int', value: '0', min: 0, max: 65535 }),
    item({ key: 'MAX_UPLOAD_MB', kind: 'int', value: '4096', min: 1, max: 1048576 }),
    item({
      key: 'AUTOTAG_ANALYZERS',
      kind: 'multi',
      value: 'builtin',
      options: [
        { value: 'builtin' },
        { value: 'command', blocked: 'needs_command' },
        { value: 'claude' },
      ],
    }),
    item({ key: 'AUTOTAG_MIN_CONFIDENCE', kind: 'number', value: '0.5', min: 0, max: 1 }),
    item({
      key: 'AUTOTAG_DEVICE',
      kind: 'choice',
      value: 'auto',
      options: [{ value: 'auto' }, { value: 'cpu' }, { value: 'gpu' }],
    }),
    item({
      key: 'CUTOUT_DEVICE',
      kind: 'choice',
      value: 'auto',
      options: [{ value: 'auto' }, { value: 'cpu' }, { value: 'gpu' }],
    }),
    item({
      key: 'AUTOADJUST',
      kind: 'choice',
      value: 'command',
      options: [{ value: 'builtin' }, { value: 'command' }],
    }),
    item({
      key: 'AUTOADJUST_PRIOR',
      kind: 'choice',
      value: '',
      options: [{ value: '' }, { value: 'skin-bright' }],
    }),
    item({ key: 'AUTOADJUST_RETRAIN_EVERY', kind: 'int', value: '5', min: 1, max: 1000 }),
    item({
      key: 'AUTOADJUST_TEACHER',
      kind: 'choice',
      value: 'claude',
      options: [{ value: '' }, { value: 'claude' }],
    }),
    item({
      key: 'LOG_KEEP_DAYS',
      kind: 'choice',
      value: '30',
      options: [{ value: '7' }, { value: '30' }, { value: '0' }],
    }),
  ]
  let logs = { files: 24, bytes: 37.6 * 1024 ** 2, oldest: '2026-11-28' }
  const running = new Map(items.map((i) => [i.key, i.value]))
  const settings = (): ServerSettings => {
    for (const i of items) i.pending = i.value !== running.get(i.key)
    return structuredClone({
      editable: true,
      configPath: 'C:\\ProgramData\\HomeMedia\\home.env',
      pending: items.some((i) => i.pending),
      items,
    })
  }

  // 미리보기에서는 이 PC의 AI가 켜져 있고 몇 번 배운 상태로 보여 줍니다.
  const learning: NonNullable<AutotagStatus['learning']> = {
    supported: true,
    training: false,
    labels: 46,
    learned: {
      labels: 38,
      tags: ['cosplay', 'indoor', 'portrait'],
      trainedAt: '2026-12-21T12:30:00Z',
      metrics: { tested: 38, before: 9, after: 31 },
    },
  }

  // 미리보기에서는 CPU용으로 설치된 서버에서 시작하고, 설치를 누르면 단계가 하나씩 넘어갑니다.
  let gpuBuild = false
  const root = 'C:\\ProgramData\\HomeMedia\\'
  const file = (tool: AiFile['tool'], name: string, x: Partial<AiFile>): AiFile => ({
    id: `${tool}/${name}`,
    tool,
    kind: 'env',
    path: `${root}${tool}\\${name.replaceAll('/', '\\')}`,
    bytes: 0,
    used: false,
    broken: false,
    recent: false,
    removable: !x.used || !!x.broken,
    ...x,
  })
  const py312 = { python: '3.12.10', pythonHome: 'C:\\Users\\me\\AppData\\Local\\Python312' }
  const py313 = { python: '3.13.1', pythonHome: 'C:\\Program Files\\Python313' }
  let files = [
    file('autotag', 'venv', { bytes: 1.3 * 1024 ** 3, ...py312 }),
    file('autotag', 'venv-gpu', { bytes: 5.2 * 1024 ** 3, used: true, ...py312 }),
    file('autotag', 'model', { kind: 'model', bytes: 605 * 1024 ** 2, used: true }),
    file('autoadjust', 'venv', { bytes: 96 * 1024 ** 2, used: true, broken: true, ...py312 }),
    file('cutout', 'venv', { bytes: 210 * 1024 ** 2, used: true, ...py313 }),
    file('cutout', 'model/BiRefNet-general-bb_swin_v1_tiny-epoch_232.onnx', {
      kind: 'model',
      bytes: 214 * 1024 ** 2,
      used: true,
    }),
    file('cutout', 'model/BiRefNet-general-epoch_244.onnx.part', {
      kind: 'leftover',
      bytes: 380 * 1024 ** 2,
    }),
  ]
  let step = 0

  return {
    async aiStatus(signal): Promise<AiStatus> {
      await wait(signal)
      if (step > 0 && ++step > 5) {
        step = 0
        gpuBuild = true
      }
      const choice = running.get('AUTOTAG_DEVICE') as 'auto' | 'cpu' | 'gpu'
      const gpu = gpuBuild && choice !== 'cpu'
      return {
        gpu: { name: 'NVIDIA GeForce RTX 4070 Ti SUPER', memoryMB: 16376, driver: '591.44' },
        canSetupGpu: true,
        canClean: true,
        setup: { running: step > 0, step },
        models: [
          {
            id: 'autotag',
            state: 'ready',
            setting: 'AUTOTAG_DEVICE',
            choice,
            runtime: {
              device: gpu ? 'cuda' : 'cpu',
              reason: gpu || choice === 'cpu' ? undefined : 'cpu_build',
              library: gpuBuild ? 'PyTorch 2.14.1+cu130' : 'PyTorch 2.14.1+cpu',
              model: 'CLIP ViT-B/32',
            },
          },
          {
            id: 'autoadjust',
            state: running.get('AUTOADJUST') === 'command' ? 'ready' : 'off',
            runtime: { device: 'cpu', library: 'NumPy' },
          },
          {
            id: 'cutout',
            state: 'ready',
            setting: 'CUTOUT_DEVICE',
            choice: running.get('CUTOUT_DEVICE') as 'auto' | 'cpu' | 'gpu',
            runtime: {
              device: running.get('CUTOUT_DEVICE') === 'cpu' ? 'cpu' : 'dml',
              library: 'onnxruntime 1.24.4',
              model: 'birefnet',
            },
          },
        ],
      }
    },
    async setupGpu() {
      await wait()
      step = 1
    },
    async aiFiles(signal) {
      await wait(signal)
      return { items: structuredClone(files) }
    },
    async removeAiFiles(ids) {
      await wait()
      const gone = files.filter((x) => ids.includes(x.id))
      files = files.filter((x) => !ids.includes(x.id))
      return { freed: gone.reduce((sum, x) => sum + x.bytes, 0) }
    },
    async autotagStatus(signal) {
      await wait(signal)
      return structuredClone({
        enabled: true,
        analyzer: 'builtin+command',
        counts: { pending: 0, done: 120, failed: 0, skipped: 0 },
        learning,
      })
    },
    async reanalyzeAll() {
      await wait()
      return { queued: totals().find((m) => m.type === 'image')?.count ?? 0 }
    },
    async trainAutotag() {
      await wait()
      learning.learned = {
        ...learning.learned!,
        labels: learning.labels,
        trainedAt: new Date().toISOString(),
        metrics: { tested: 46, before: 11, after: 39 },
      }
    },
    async serverStatus(signal) {
      await wait(signal)
      return {
        version: 'v0.1.0',
        mode: 'service',
        os: 'windows',
        arch: 'amd64',
        hostname: 'HOME-PC',
        executable: 'C:\\Program Files\\HomeMedia\\home.exe',
        startedAt: new Date(startedAt).toISOString(),
        uptimeSeconds: Math.floor((Date.now() - startedAt) / 1000),
        memoryBytes: 148 * 1024 ** 2,
        port: Number(running.get('SERVER_PORT')),
        galleryPort: Number(running.get('GALLERY_PORT')),
        logPath: 'C:\\ProgramData\\HomeMedia\\logs\\server.log',
        logs: { ...logs, keepDays: Number(running.get('LOG_KEEP_DAYS')) },
        media: totals(),
        databaseBytes: 3.4 * 1024 ** 2,
        disks: [
          { uses: ['media'], path: 'D:\\media', total: 1863 * GB, free: 1204 * GB },
          {
            uses: ['data'],
            path: 'C:\\ProgramData\\HomeMedia\\data',
            total: 476 * GB,
            free: 38 * GB,
          },
        ],
        storage: { kind: 'local', state: 'ok' },
        autotag: {
          enabled: running.get('AUTOTAG_ANALYZERS') !== 'off',
          analyzer: running.get('AUTOTAG_ANALYZERS')!.replace(',', '+'),
          pending: 0,
          failed: 0,
        },
        autoAdjust: running.get('AUTOADJUST') as 'builtin' | 'command',
        canRestart: true,
        lastRestart,
      }
    },
    async serverSettings(signal) {
      await wait(signal)
      return settings()
    },
    async saveServerSettings(values) {
      await wait()
      const server = values.SERVER_PORT ?? items[0].value
      if ((values.GALLERY_PORT ?? items[1].value) === server) {
        throw new ApiError(422, 'invalid_setting', '두 포트가 같습니다', 'GALLERY_PORT')
      }
      if (values.SERVER_PORT === '80') {
        throw new ApiError(409, 'port_in_use', '포트 80 을 열 수 없습니다', 'SERVER_PORT')
      }
      for (const i of items) i.value = values[i.key] ?? i.value
      return settings()
    },
    async clearLogs() {
      await wait()
      const freed = logs.bytes
      logs = { files: 1, bytes: 0, oldest: new Date().toISOString().slice(0, 10) }
      return { freed }
    },
    async restartServer() {
      await wait()
      for (const i of items) running.set(i.key, i.value)
      startedAt = Date.now()
      lastRestart = { at: new Date(startedAt).toISOString(), rolledBack: false }
    },
  }
}
