'use client'

import { interviewApi } from '@/lib/interview'
import { newClientUtteranceId } from '../utteranceSave'
import { buildCompanyInfo } from '../utils'
import type { InterviewCompany, Position, Utterance } from '../types'
import type { InterviewStage } from '../interviewStage'
import type { Dispatch, RefObject, SetStateAction } from 'react'

type CompanyFields = {
  interviewCompany: InterviewCompany | null
  selectedPosition: Position
  interviewStage: InterviewStage | ''
  resumeReference: boolean
  companyQuestionHints: string[]
  totalQuestionCount: number
}

type RealtimeSession = CompanyFields & {
  sessionId: number
  stream: MediaStream
  aiAudioRef: RefObject<HTMLAudioElement | null>
  setAiSpeaking: (v: boolean) => void
  setTurnPending: (v: boolean) => void
  setIsRecording: (v: boolean) => void
  setUtterances: Dispatch<SetStateAction<Utterance[]>>
  setPartialAi: Dispatch<SetStateAction<string>>
  setPartialUser: Dispatch<SetStateAction<string>>
  setErrorMessage: Dispatch<SetStateAction<string | null>>
  setUtteranceSaveFailed: Dispatch<SetStateAction<boolean>>
  setQuestionCategory: Dispatch<SetStateAction<string | null>>
  setIsDeepeningQuestion: Dispatch<SetStateAction<boolean>>
  setTotalQuestionCount: Dispatch<SetStateAction<number>>
}

/**
 * 実験用の会話 Realtime。既定の Turn は呼ばない。
 * SDP は自社の /realtime/call が中継する。staging の CSP は api.openai.com への接続を許可していない。
 */
export function createInterviewRealtime() {
  let pc: RTCPeerConnection | null = null
  let dc: RTCDataChannel | null = null
  let mic: MediaStreamTrack[] = []
  let session: RealtimeSession | null = null
  let pendingInstructions = ''
  let answerWait: ((text: string) => void) | null = null
  let closed = false

  const companyBody = () => {
    if (!session) throw new Error('realtime session missing')
    return {
      company_name: session.interviewCompany?.name || '',
      company_reading: session.interviewCompany?.name_reading || '',
      position: session.selectedPosition?.title || '',
      company_info: buildCompanyInfo(session.interviewCompany),
      company_id: session.interviewCompany?.id || 0,
      company_type: session.selectedPosition?.category || 'general',
      total_questions: session.totalQuestionCount,
    }
  }

  const send = (event: Record<string, unknown>) => {
    if (!dc || dc.readyState !== 'open') throw new Error('面接の音声接続が切れています。')
    dc.send(JSON.stringify(event))
  }

  const save = async (role: 'user' | 'ai', text: string) => {
    if (!session || !text.trim()) return ''
    try {
      const saved = await interviewApi.saveRealtimeUtterance(session.sessionId, {
        role,
        text: text.trim(),
        client_utterance_id: newClientUtteranceId(),
        ...companyBody(),
      })
      if (saved.instructions) pendingInstructions = saved.instructions
      if (saved.question_category) session.setQuestionCategory(saved.question_category)
      if (typeof saved.is_deepening === 'boolean') session.setIsDeepeningQuestion(saved.is_deepening)
      if (saved.total_questions && saved.total_questions > 0) session.setTotalQuestionCount(saved.total_questions)
      return saved.text || text.trim()
    } catch {
      session.setUtteranceSaveFailed(true)
      return text.trim()
    }
  }

  const ask = () => {
    if (pendingInstructions) {
      send({ type: 'session.update', session: { type: 'realtime', instructions: pendingInstructions } })
      pendingInstructions = ''
    }
    send({ type: 'response.create' })
  }

  const onEvent = (raw: string) => {
    if (!session || closed) return
    let event: { type?: string; transcript?: string; delta?: string }
    try {
      event = JSON.parse(raw) as { type?: string; transcript?: string; delta?: string }
    } catch {
      return
    }
    if (event.type === 'response.output_audio_transcript.delta' && event.delta) {
      session.setPartialAi((prev) => prev + event.delta)
    }
    if (event.type === 'conversation.item.input_audio_transcription.delta' && event.delta) {
      session.setPartialUser((prev) => prev + event.delta)
    }
    if (event.type === 'conversation.item.input_audio_transcription.completed') {
      const text = (event.transcript || '').trim()
      session.setPartialUser('')
      if (text) {
        session.setUtterances((prev) => [...prev, { role: 'user', text }])
        void save('user', text).then((saved) => {
          answerWait?.(saved)
          answerWait = null
        })
      } else {
        answerWait?.('')
        answerWait = null
      }
    }
    if (event.type === 'response.output_audio_transcript.done') {
      const text = (event.transcript || '').trim()
      session.setPartialAi('')
      if (text) {
        void save('ai', text).then((saved) => {
          session?.setUtterances((prev) => [...prev, { role: 'ai', text: saved }])
        })
      }
    }
    if (event.type === 'response.done') {
      session.setAiSpeaking(false)
      session.setTurnPending(false)
    }
    if (event.type === 'error') {
      session.setTurnPending(false)
      session.setErrorMessage('面接官の応答を受け取れませんでした。もう一度お試しください。')
    }
  }

  return {
    async connect(next: RealtimeSession) {
      closed = false
      session = next
      mic = next.stream.getAudioTracks()
      for (const track of mic) track.enabled = false

      pc = new RTCPeerConnection()
      pc.ontrack = (event) => {
        const el = new Audio()
        next.aiAudioRef.current = el
        el.srcObject = event.streams[0] ?? new MediaStream([event.track])
        next.setAiSpeaking(true)
        void el.play().catch(() => {
          next.setErrorMessage('面接官の音声を再生できませんでした。画面を一度操作してから、もう一度お試しください。')
        })
      }
      for (const track of mic) pc.addTrack(track, next.stream)
      dc = pc.createDataChannel('oai-events')
      dc.addEventListener('message', (message) => onEvent(String(message.data)))

      const offer = await pc.createOffer()
      await pc.setLocalDescription(offer)
      if (pc.iceGatheringState !== 'complete') {
        await new Promise<void>((resolve, reject) => {
          const timer = setTimeout(() => reject(new Error('面接の音声接続がタイムアウトしました。')), 10_000)
          const done = () => {
            if (pc?.iceGatheringState !== 'complete') return
            clearTimeout(timer)
            resolve()
          }
          pc?.addEventListener('icegatheringstatechange', done)
          done()
        })
      }
      const sdp = pc.localDescription?.sdp
      if (!sdp) throw new Error('面接の音声接続を開始できませんでした。')
      const answer = await interviewApi.createRealtimeCall({
        interview_id: next.sessionId,
        sdp,
        stage: next.interviewStage,
        resume_reference: next.resumeReference,
        question_hints: next.companyQuestionHints.slice(0, 5).map((question) => question.slice(0, 300)),
        ...companyBody(),
      })
      await pc.setRemoteDescription({ type: 'answer', sdp: answer })
      await new Promise<void>((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error('面接の音声接続がタイムアウトしました。')), 10_000)
        const ready = () => {
          if (dc?.readyState !== 'open') return
          clearTimeout(timer)
          resolve()
        }
        dc?.addEventListener('open', ready)
        ready()
      })
      next.setTurnPending(true)
      send({ type: 'response.create' })
    },

    beginAnswer() {
      if (!session || closed) return
      for (const track of mic) track.enabled = true
      session.setIsRecording(true)
      session.setPartialUser('')
      try {
        send({ type: 'input_audio_buffer.clear' })
      } catch {
        session.setErrorMessage('回答を開始できませんでした。もう一度お試しください。')
      }
    },

    async endAnswer() {
      if (!session || closed) return
      session.setIsRecording(false)
      session.setTurnPending(true)
      for (const track of mic) track.enabled = false
      const transcript = new Promise<string>((resolve) => {
        answerWait = resolve
        setTimeout(() => {
          if (answerWait === resolve) {
            answerWait = null
            resolve('')
          }
        }, 4000)
      })
      try {
        send({ type: 'input_audio_buffer.commit' })
      } catch (error) {
        session.setTurnPending(false)
        session.setErrorMessage(error instanceof Error ? error.message : '回答を送れませんでした。')
        return
      }
      await transcript
      if (closed) return
      try {
        ask()
      } catch (error) {
        session.setTurnPending(false)
        session.setErrorMessage(error instanceof Error ? error.message : '面接官の応答を開始できませんでした。')
      }
    },

    async sendText(text: string) {
      if (!session || closed) return
      const trimmed = text.trim()
      if (!trimmed) return
      session.setTurnPending(true)
      session.setUtterances((prev) => [...prev, { role: 'user', text: trimmed }])
      await save('user', trimmed)
      if (closed) return
      send({
        type: 'conversation.item.create',
        item: { type: 'message', role: 'user', content: [{ type: 'input_text', text: trimmed }] },
      })
      ask()
    },

    close() {
      closed = true
      answerWait = null
      for (const track of mic) track.enabled = false
      dc?.close()
      pc?.close()
      dc = null
      pc = null
      session = null
    },
  }
}

export type InterviewRealtime = ReturnType<typeof createInterviewRealtime>
