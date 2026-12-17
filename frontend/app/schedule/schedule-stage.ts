import { scheduleStageColor } from '@/lib/design/tokens'
import { SCHEDULE_STAGES, type ScheduleStage } from '@/lib/student-theme'

// カレンダーの帯に出す略称。種類を色だけでなく文字でも示す（#2218）
// 段階の一覧は lib/student-theme.ts の SCHEDULE_STAGES が正。段階を足したときに略称の漏れを型で見つけられるよう Record にする。
// 色は同じファイルの SCHEDULE_STAGE_COLORS（白文字で 4.5:1 以上・高コントラストに追従。#2219）
const STAGE_SHORT: Record<ScheduleStage, string> = {
  書類選考: '書類',
  '1次面接': '1次',
  '2次面接': '2次',
  最終面接: '最終',
  内定: '内定',
  その他: '他',
}

/** 段階の塗りの色。知らない種類は「その他」の色にする */
export function stageColor(stage: string): string {
  return scheduleStageColor(SCHEDULE_STAGES.find(option => option === stage) ?? 'その他')
}

/** カレンダーの帯に出す種類の略称。知らない種類はそのまま出す */
export function stageShort(stage: string): string {
  const knownStage = SCHEDULE_STAGES.find(option => option === stage)
  return knownStage ? STAGE_SHORT[knownStage] : stage
}
