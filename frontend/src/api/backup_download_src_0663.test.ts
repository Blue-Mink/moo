// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { backupDownloadPath } from './client'

// 0.6.663：备份下载改走真实同源 URL。路径必须是绝对 /api 路径 + enc 名称 +
// download=1（后端据该参数回 octet-stream，WebView 才会交给系统下载通道）。
describe('backupDownloadPath', () => {
  it('拼出 download=1 的真实下载路径', () => {
    expect(backupDownloadPath('moo-backup-20261211-223423.json')).toBe(
      '/api/backups/moo-backup-20261211-223423.json/download?download=1',
    )
  })

  it('对名称做 URL 编码，避免注入查询/路径', () => {
    expect(backupDownloadPath('a b&c?.json')).toBe(
      '/api/backups/a%20b%26c%3F.json/download?download=1',
    )
  })
})
