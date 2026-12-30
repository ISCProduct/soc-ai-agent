'use client'

import { interviewApi } from '@/lib/interview'
import { realtimeOutputCutOff } from '../realtimeResponse'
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
  setQuestionCutOff: Dispatch<SetStateAction<boolean>>
}

const PREPARE_FAILED = '次の質問の準備ができませんでした。もう一度お試しください。'
const RESPONSE_FAILED = '面接官の応答を受け取れませんでした。もう一度お試しください。'
const ANSWER_UNHEARD = '回答を聞き取れませんでした。もう一度質問を聞いてください。'
/** 質問の再試行で解決する失敗。質問が正常に完了したら消す。音声再生の失敗などは残す。 */
const RETRY_RESOLVED_ERRORS = new Set([PREPARE_FAILED, RESPONSE_FAILED, ANSWER_UNHEARD])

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
  let pendingAiTranscript = ''
  let responseSettled = false
  let responseCutOff = false
  let activeResponseID = ''
  let ignoreTranscript = false
  let sessionWait: ((ok: boolean) => void) | null = null
  let answerWait: ((text: string) => void) | null = null
  let pendingUserText = ''
  let pendingUserID = ''
  let pendingUserItem = false
  let userSaveGen = 0
  let userSavePending = false
  let answerSaveStarted = false
  let dropTranscript = false
  let answerItemID = ''
  let awaitingCommit = false
  let abandonedCommits = 0
  const abandonedItemIDs = new Set<string>()
  const heldTranscripts = new Map<string, string>()
  let retrying = false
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
    if (!session || !text.trim()) return { ok: false, text: '' }
    if (role === 'user' && !pendingUserID) pendingUserID = newClientUtteranceId()
    const gen = role === 'user' ? ++userSaveGen : 0
    if (role === 'user') userSavePending = true
    const stale = () => role === 'user' && gen !== userSaveGen
    try {
      const saved = await interviewApi.saveRealtimeUtterance(session.sessionId, {
        role,
        text: text.trim(),
        client_utterance_id: role === 'user' ? pendingUserID : newClientUtteranceId(),
        ...companyBody(),
      })
      if (closed || !session || stale()) return { ok: false, text: text.trim() }
      if (role === 'user' && !saved.instructions) {
        pendingUserText = text.trim()
        blockUntilRetry()
        session.setErrorMessage(PREPARE_FAILED)
        return { ok: false, text: saved.text || text.trim() }
      }
      if (saved.instructions) pendingInstructions = saved.instructions
      if (role === 'user') {
        pendingUserID = ''
        pendingUserText = ''
        session.setErrorMessage(null)
      }
      if (saved.question_category) session.setQuestionCategory(saved.question_category)
      if (typeof saved.is_deepening === 'boolean') session.setIsDeepeningQuestion(saved.is_deepening)
      if (saved.total_questions && saved.total_questions > 0) session.setTotalQuestionCount(saved.total_questions)
      return { ok: true, text: saved.text || text.trim() }
    } catch {
      if (closed || !session || stale()) return { ok: false, text: text.trim() }
      session.setUtteranceSaveFailed(true)
      if (role === 'user') {
        pendingUserText = text.trim()
        blockUntilRetry()
        session.setErrorMessage(PREPARE_FAILED)
      }
      return { ok: false, text: text.trim() }
    } finally {
      if (role === 'user' && gen === userSaveGen) userSavePending = false
    }
  }

  const waitForSessionUpdate = () => new Promise<boolean>((resolve) => {
    const timer = setTimeout(() => {
      if (sessionWait !== settle) return
      sessionWait = null
      resolve(false)
    }, 4000)
    const settle = (ok: boolean) => {
      clearTimeout(timer)
      resolve(ok)
    }
    sessionWait = settle
  })

  const blockUntilRetry = () => {
    responseCutOff = true
    session?.setQuestionCutOff(true)
    session?.setTurnPending(false)
  }

  const ask = async () => {
    pendingAiTranscript = ''
    responseSettled = false
    activeResponseID = ''
    ignoreTranscript = true
    if (pendingInstructions) {
      const instructions = pendingInstructions
      const updated = waitForSessionUpdate()
      try {
        send({ type: 'session.update', session: { type: 'realtime', instructions } })
      } catch (error) {
        sessionWait?.(false)
        sessionWait = null
        blockUntilRetry()
        throw error
      }
      const ok = await updated
      if (closed) return
      if (!ok) {
        blockUntilRetry()
        session?.setErrorMessage(PREPARE_FAILED)
        return
      }
      pendingInstructions = ''
    }
    responseCutOff = false
    session?.setQuestionCutOff(false)
    try {
      send({ type: 'response.create' })
    } catch (error) {
      blockUntilRetry()
      throw error
    }
  }

  const commitAiTranscript = () => {
    if (!session || !pendingAiTranscript) return
    const text = pendingAiTranscript
    pendingAiTranscript = ''
    void save('ai', text).then((saved) => {
      session?.setUtterances((prev) => [...prev, { role: 'ai', text: saved.text }])
    })
  }

  const acceptTranscript = (itemID: string | undefined, text: string) => {
    if (!session) return
    if (itemID && abandonedItemIDs.has(itemID)) return
    // 書き起こしは到着順ではなく、commit した item に合わせる。
    if (itemID && !answerItemID) {
      heldTranscripts.set(itemID, text)
      return
    }
    if (itemID && answerItemID && itemID !== answerItemID) return
    // 待ちを打ち切ったあとの書き起こしは保存しない。保存すると計画だけ進み、次の質問が始まらない。
    if (dropTranscript) return
    session.setPartialUser('')
    if (text) {
      answerSaveStarted = true
      session.setUtterances((prev) => [...prev, { role: 'user', text }])
      void save('user', text).then((saved) => {
        answerSaveStarted = false
        answerWait?.(saved.ok ? saved.text : '')
        answerWait = null
      })
    } else {
      answerWait?.('')
      answerWait = null
    }
  }

  const onEvent = (raw: string) => {
    if (!session || closed) return
    let event: {
      type?: string
      transcript?: string
      delta?: string
      item_id?: string
      response_id?: string
      response?: { id?: string; status?: string; status_details?: { reason?: string } | null } | null
      error?: { code?: string } | null
    }
    try {
      event = JSON.parse(raw) as typeof event
    } catch {
      return
    }
    if (event.type === 'response.output_audio_transcript.delta' && event.delta) {
      if (ignoreTranscript || (activeResponseID && event.response_id && event.response_id !== activeResponseID)) return
      session.setPartialAi((prev) => prev + event.delta)
    }
    if (event.type === 'input_audio_buffer.committed' && event.item_id) {
      awaitingCommit = false
      if (abandonedCommits > 0) {
        abandonedCommits -= 1
        abandonedItemIDs.add(event.item_id)
        heldTranscripts.delete(event.item_id)
      } else {
        answerItemID = event.item_id
        const held = heldTranscripts.get(event.item_id)
        if (held !== undefined) {
          heldTranscripts.delete(event.item_id)
          acceptTranscript(event.item_id, held)
        }
      }
    }
    if (event.type === 'conversation.item.input_audio_transcription.delta' && event.delta) {
      if (event.item_id && (abandonedItemIDs.has(event.item_id) || (answerItemID && event.item_id !== answerItemID))) return
      session.setPartialUser((prev) => prev + event.delta)
    }
    if (event.type === 'conversation.item.input_audio_transcription.completed') {
      acceptTranscript(event.item_id, (event.transcript || '').trim())
    }
    if (event.type === 'session.updated') {
      sessionWait?.(true)
      sessionWait = null
    }
    if (event.type === 'response.created') {
      activeResponseID = event.response?.id || ''
      ignoreTranscript = false
    }
    if (event.type === 'response.output_audio_transcript.done') {
      if (ignoreTranscript || (activeResponseID && event.response_id && event.response_id !== activeResponseID)) return
      const text = (event.transcript || '').trim()
      session.setPartialAi('')
      pendingAiTranscript = responseCutOff ? '' : text
      if (responseSettled && !responseCutOff) commitAiTranscript()
    }
    if (event.type === 'response.done') {
      if (activeResponseID && event.response?.id && event.response.id !== activeResponseID) return
      responseSettled = true
      session.setAiSpeaking(false)
      if (realtimeOutputCutOff(event)) {
        // 発話本文は出さない。理由だけ残す。
        console.warn('realtime response incomplete', event.response?.status_details?.reason)
        responseCutOff = true
        pendingAiTranscript = ''
        session.setPartialAi('')
        session.setQuestionCutOff(true)
        session.setTurnPending(false)
        return
      }
      // 遅れて届いた error が内部の中断だけを残すと、表示は回答できるのに回答を始められない。
      responseCutOff = false
      session.setQuestionCutOff(false)
      session.setTurnPending(false)
      session.setErrorMessage((prev) => (prev && RETRY_RESOLVED_ERRORS.has(prev) ? null : prev))
      commitAiTranscript()
    }
    if (event.type === 'error') {
      // 打ち切った commit の空バッファ error は committed の代わり。破棄待ちを1件解き、今の質問は止めない。
      if (!awaitingCommit && abandonedCommits > 0 && event.error?.code === 'input_audio_buffer_commit_empty') {
        abandonedCommits -= 1
        return
      }
      if (sessionWait) {
        sessionWait(false)
        sessionWait = null
        return
      }
      // 空バッファの commit は error になり committed が来ない。待ちを残すと次の committed まで捨てる。
      if (awaitingCommit && answerWait && !answerSaveStarted) {
        awaitingCommit = false
        dropTranscript = true
        const settle = answerWait
        answerWait = null
        settle('')
      }
      blockUntilRetry()
      session.setErrorMessage(RESPONSE_FAILED)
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
      next.setQuestionCutOff(false)
      await ask()
    },

    beginAnswer() {
      if (!session || closed || responseCutOff || pendingInstructions || userSavePending || answerWait || answerSaveStarted) return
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
      answerSaveStarted = false
      dropTranscript = false
      answerItemID = ''
      heldTranscripts.clear()
      const transcript = new Promise<string>((resolve) => {
        answerWait = resolve
        // ponytail: 書き起こし待ちの上限は保存APIと同じ15秒。これより遅い書き起こしは捨てて再試行する。
        setTimeout(() => {
          if (answerWait === resolve && !answerSaveStarted) {
            answerWait = null
            dropTranscript = true
            if (answerItemID) abandonedItemIDs.add(answerItemID)
            else if (awaitingCommit) abandonedCommits += 1
            awaitingCommit = false
            answerItemID = ''
            heldTranscripts.clear()
            resolve('')
          }
        }, 15000)
      })
      try {
        awaitingCommit = true
        send({ type: 'input_audio_buffer.commit' })
      } catch (error) {
        awaitingCommit = false
        answerWait = null
        session.setTurnPending(false)
        session.setErrorMessage(error instanceof Error ? error.message : '回答を送れませんでした。')
        return
      }
      const saved = await transcript
      if (closed) return
      if (!saved) {
        if (dropTranscript) {
          blockUntilRetry()
          session.setErrorMessage(ANSWER_UNHEARD)
          return
        }
        session.setTurnPending(false)
        return
      }
      try {
        await ask()
      } catch (error) {
        session.setTurnPending(false)
        session.setErrorMessage(error instanceof Error ? error.message : '面接官の応答を開始できませんでした。')
      }
    },

    async sendText(text: string) {
      if (!session || closed || responseCutOff || pendingInstructions || pendingUserText || userSavePending || answerWait || answerSaveStarted) return
      const trimmed = text.trim()
      if (!trimmed) return
      session.setTurnPending(true)
      session.setUtterances((prev) => [...prev, { role: 'user', text: trimmed }])
      pendingUserItem = true
      const saved = await save('user', trimmed)
      if (closed) return
      if (!saved.ok) {
        session.setTurnPending(false)
        return
      }
      send({
        type: 'conversation.item.create',
        item: { type: 'message', role: 'user', content: [{ type: 'input_text', text: trimmed }] },
      })
      pendingUserItem = false
      await ask()
    },

    retryQuestion() {
      if (!session || closed || retrying) return
      retrying = true
      session.setTurnPending(true)
      void (async () => {
        if (pendingUserText) {
          const text = pendingUserText
          const saved = await save('user', text)
          if (closed) return
          if (!saved.ok) {
            blockUntilRetry()
            return
          }
          if (pendingUserItem) {
            send({
              type: 'conversation.item.create',
              item: { type: 'message', role: 'user', content: [{ type: 'input_text', text }] },
            })
            pendingUserItem = false
          }
        }
        await ask()
      })().catch((error: unknown) => {
        blockUntilRetry()
        session?.setErrorMessage(error instanceof Error ? error.message : '面接官の応答を開始できませんでした。')
      }).finally(() => {
        retrying = false
      })
    },

    close() {
      closed = true
      sessionWait?.(false)
      sessionWait = null
      answerWait = null
      dropTranscript = true
      answerItemID = ''
      heldTranscripts.clear()
      pendingUserText = ''
      pendingUserID = ''
      pendingUserItem = false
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
