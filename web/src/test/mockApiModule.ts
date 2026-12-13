// 화면 테스트에서 vi.mock('../api', () => mockApiModule()) 로 씁니다.
// 서버 대신 지연 없는 목업 API 를 넣어서 실제 화면 흐름을 그대로 확인합니다.
export async function mockApiModule() {
  const types = await import('../api/types')
  const { createMockApi } = await import('../api/mock')
  return { ...types, isMockMode: false, api: createMockApi({ latency: 0 }) }
}
