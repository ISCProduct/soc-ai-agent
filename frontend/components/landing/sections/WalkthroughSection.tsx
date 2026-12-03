import { LandingWalkthrough } from '../LandingWalkthrough'
import { LandingSection } from './LandingSection'

/** 使ってみる。ここが一番大きい（情報の強弱）。 */
export function WalkthroughSection() {
  return (
    <LandingSection
      id="walkthrough"
      tinted
      label="使ってみる"
      title="面接の前日に、答えが出てこないとき。"
    >
      <LandingWalkthrough />
    </LandingSection>
  )
}
