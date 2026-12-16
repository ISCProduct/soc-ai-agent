'use client'

import { useEffect, useMemo, useRef, useState } from 'react'
import { Box, Button, Stack, Typography } from '@mui/material'
import { Document, Page, pdfjs } from 'react-pdf'
import 'react-pdf/dist/Page/TextLayer.css'
import { companyAuthService } from '@/lib/company/auth'

pdfjs.GlobalWorkerOptions.workerSrc = new URL('pdfjs-dist/build/pdf.worker.min.mjs', import.meta.url).toString()

const options = {
  cMapUrl: '/pdfjs/cmaps/',
  cMapPacked: true,
  standardFontDataUrl: '/pdfjs/standard_fonts/',
  disableRange: true,
  disableStream: true,
  enableXfa: false,
}
const loading = <Typography role="status">履歴書PDFを読み込んでいます</Typography>

export default function SharedResumePdf({ url, onError }: { url: string; onError: () => void }) {
  const container = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  const [page, setPage] = useState(1)
  const [pages, setPages] = useState(0)
  const file = useMemo(() => ({
    url: '/api/company-portal/resume-pdf',
    httpHeaders: { ...companyAuthService.getAuthHeaders(), 'X-Resume-View': url.split('#')[1] ?? '' },
  }), [url])

  useEffect(() => {
    const node = container.current
    if (!node) return
    const observer = new ResizeObserver(() => setWidth(Math.min(node.clientWidth, 720)))
    observer.observe(node)
    return () => observer.disconnect()
  }, [])

  // 読み込み失敗をページ全体のエラー境界へ投げず、ビューア内の再試行へ渡す。
  return (
    <Box ref={container} sx={{ width: '100%' }}>
      <Document suspense={false} file={file} options={options} loading={loading} error={null} onLoadError={onError}
        onSourceError={onError} onLoadSuccess={({ numPages }) => setPages(numPages)}>
        {width > 0 && (
          <Box sx={{ display: 'flex', justifyContent: 'center' }}>
            <Page suspense={false} pageNumber={page} width={width} renderAnnotationLayer={false}
              onLoadError={onError} onRenderError={onError} loading={loading} />
          </Box>
        )}
      </Document>
      {pages > 1 && (
        <Stack direction="row" spacing={1} justifyContent="center" alignItems="center" sx={{ mt: 2 }}>
          <Button disabled={page <= 1} onClick={() => setPage(page - 1)}>前のページ</Button>
          <Typography role="status">{page} / {pages}</Typography>
          <Button disabled={page >= pages} onClick={() => setPage(page + 1)}>次のページ</Button>
        </Stack>
      )}
    </Box>
  )
}
