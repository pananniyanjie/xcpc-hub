import { computed } from 'vue'
import { useContestStore } from '@/app/stores/contest'

/**
 * Team vs Individual Participation Mode Vocabulary Dictionary (Doc 13 §3, MD-02, F-MD-02).
 * Pages must read entry/member terms from useTerms() instead of hardcoding "队伍/队员".
 */
type Mode = 'team' | 'individual'

/** overrideMode 可以是固定值，也可以是取值函数（公开页、大屏从各自接口返回的 participation_mode 读取） */
export function useTerms(overrideMode?: Mode | (() => Mode | string | undefined | null)) {
  const contestStore = useContestStore()
  const isIndividual = computed(() => {
    const override = typeof overrideMode === 'function' ? overrideMode() : overrideMode
    const mode = override || contestStore.currentContest?.participation_mode || 'team'
    return mode === 'individual'
  })

  const terms = computed(() => {
    if (isIndividual.value) {
      return {
        mode: 'individual' as const,
        entry: '选手',
        entryName: '姓名',
        entries: '参赛选手',
        entryCount: (n: number | string) => `${n} 名选手`,
        unitSuffix: '人',
        members: '',
        dossier: '选手档案',
        girlTag: '女选手',
        freshmanTag: '新生',
        starTag: '打星选手',
        teamsNav: '选手与报名',
        coachScope: '我指导的选手',
        account: '选手账号',
        bestGirl: '最佳女选手奖',
        bestFreshman: '最佳新生奖',
        orgCap: '同校获奖人数上限',
        importBtn: '导入选手',
        addBtn: '添加选手',
        short: '人',
        thisEntry: '该选手',
        perEntry: '每人',
        formalTag: '正式选手',
      }
    }
    return {
      mode: 'team' as const,
      entry: '队伍',
      entryName: '队名',
      entries: '参赛队伍',
      entryCount: (n: number | string) => `${n} 支队伍`,
      unitSuffix: '支',
      members: '队员',
      dossier: '队伍档案',
      girlTag: '女队',
      freshmanTag: '新生队',
      starTag: '打星队',
      teamsNav: '队伍与报名',
      coachScope: '我指导的队伍',
      account: '队伍账号',
      bestGirl: '最佳女队奖',
      bestFreshman: '最佳新生队奖',
      orgCap: '同校获奖队伍上限',
      importBtn: '导入队伍',
      addBtn: '添加队伍',
      short: '队',
      thisEntry: '该队',
      perEntry: '每队',
      formalTag: '正式队',
    }
  })

  return { isIndividual, terms }
}
