/**
 * `Date` だけを固定する（SOCAIAGENT-1104）。実行日の実時刻を使うと、月末や日付の変わり目でテストが落ちうる。
 * タイマーは本物のままにして、waitFor などは普段どおり動かす。戻すときは jest.useRealTimers()。
 */
export function fixDate(now: Date) {
  jest.useFakeTimers({
    now,
    doNotFake: [
      'hrtime', 'nextTick', 'performance', 'queueMicrotask',
      'requestAnimationFrame', 'cancelAnimationFrame', 'requestIdleCallback', 'cancelIdleCallback',
      'setImmediate', 'clearImmediate', 'setInterval', 'clearInterval', 'setTimeout', 'clearTimeout',
    ],
  })
}
