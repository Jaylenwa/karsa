import { useState, useEffect, useRef } from 'react'
import { motion, AnimatePresence } from 'motion/react'
import { Check, ChevronRight } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'
import { MarkdownRenderer } from '../MarkdownRenderer'
import type { Question, QuestionOption } from '@/services/types'
import { collapseContentMotion, collapseTransition, smoothLayoutTransition } from './animations'
import { getPermissionTone } from '@/utils/permissionTone'

interface AskUserBlockProps {
  id: string
  questions: Question[]
  status: 'pending' | 'answered'
  answers?: Record<string, string>
  agentId?: string
  permissionProfile?: string
  onResolve?: (id: string, answers: Record<string, string>) => void
  className?: string
}

export function AskUserBlock({
  id,
  questions,
  status,
  answers,
  agentId,
  permissionProfile,
  onResolve,
  className,
}: AskUserBlockProps) {
  const { t } = useTranslation('markdown')
  const isAnswered = status === 'answered'
  const [collapsed, setCollapsed] = useState(isAnswered)
  const [currentQuestionIndex, setCurrentQuestionIndex] = useState(0)
  const [localAnswers, setLocalAnswers] = useState<Record<string, Record<string, boolean>>>({})
  const [otherInputs, setOtherInputs] = useState<Record<string, string>>({})
  const tone = getPermissionTone(permissionProfile)

  useEffect(() => {
    if (isAnswered) setCollapsed(true)
  }, [isAnswered])

  const handleSelect = (questionKey: string, optionLabel: string, multiSelect: boolean) => {
    setLocalAnswers((prev) => {
      const current = prev[questionKey] || {}
      if (multiSelect) {
        return { ...prev, [questionKey]: { ...current, [optionLabel]: !current[optionLabel] } }
      }
      return { ...prev, [questionKey]: { [optionLabel]: true } }
    })
  }

  const handleSubmit = () => {
    if (!onResolve) return
    const result: Record<string, string> = {}
    for (const q of questions) {
      const key = q.question
      const selected = localAnswers[key] || {}
      const selectedLabels = Object.entries(selected)
        .filter(([, v]) => v)
        .map(([k]) => k)

      if (selectedLabels.includes(t('questionOther'))) {
        result[key] = otherInputs[key] || t('questionOther')
      } else if (q.multiSelect) {
        result[key] = selectedLabels.join(', ')
      } else {
        result[key] = selectedLabels[0] || ''
      }
    }
    onResolve(id, result)
    setCollapsed(true)
  }

  const hasAnsweredQuestion = (questionKey: string): boolean => {
    const selected = localAnswers[questionKey] || {}
    return Object.values(selected).some(Boolean)
  }

  const hasAnsweredAll = questions.every(q => hasAnsweredQuestion(q.question))

  const currentQuestion = questions[currentQuestionIndex]
  const isLastQuestion = currentQuestionIndex === questions.length - 1
  const hasAnsweredCurrent = hasAnsweredQuestion(currentQuestion.question)

  const handlePrev = () => setCurrentQuestionIndex((i) => Math.max(0, i - 1))
  const handleNext = () => setCurrentQuestionIndex((i) => Math.min(questions.length - 1, i + 1))

  const parseAnswerLabels = (answer: string, q: Question): string[] => {
    if (q.multiSelect) {
      return answer.split(', ').map((s) => s.trim())
    }
    return [answer]
  }

  const isOtherAnswer = (q: Question, answer: string): boolean => {
    if (!answer) return false
    const knownLabels = q.options.map((o) => o.label)
    return !knownLabels.includes(answer)
  }

  return (
    <motion.div
      layout
      initial={{ opacity: 0, y: -6 }}
      animate={{ 
        opacity: 1, 
        y: 0,
        ...(!isAnswered ? {
          borderColor: [
            tone.pulseBorder[0],
            tone.pulseBorder[1],
            tone.pulseBorder[2],
          ],
          boxShadow: [
            tone.pulseShadow[0],
            tone.pulseShadow[1],
            tone.pulseShadow[2],
          ]
        } : {
          borderColor: 'rgba(16, 185, 129, 0.2)',
          boxShadow: '0 1px 2px 0 rgba(0, 0, 0, 0.05)'
        })
      }}
      exit={{ opacity: 0, y: -4 }}
      transition={{ 
        layout: smoothLayoutTransition,
        duration: 0.25,
        ease: [0.4, 0, 0.2, 1],
        ...(!isAnswered && {
          borderColor: {
            duration: 2,
            repeat: Infinity,
            ease: "easeInOut"
          },
          boxShadow: {
            duration: 2,
            repeat: Infinity,
            ease: "easeInOut"
          }
        })
      }}
      className={cn(
        'my-2.5 border overflow-hidden',
        isAnswered
          ? 'rounded-xl shadow-sm border-emerald-500/20 bg-gradient-to-b from-emerald-500/[0.04] to-transparent'
          : cn('rounded-xl shadow-sm bg-background/80', tone.border, tone.gradient),
        className
      )}
    >
      {isAnswered && (
        <motion.button
          layout
          onClick={() => setCollapsed(!collapsed)}
          className="w-full flex items-center gap-2.5 px-4 py-3 text-left hover:bg-black/[0.02] transition-colors"
        >
          <motion.div
            initial={{ scale: 0.85, opacity: 0 }}
            animate={{ scale: 1, opacity: 1 }}
            transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
            className="w-7 h-7 rounded-lg flex items-center justify-center flex-shrink-0 bg-emerald-500/10"
          >
            <Check className="w-4 h-4 text-emerald-600/80" />
          </motion.div>
          <span className="text-[13px] font-semibold text-emerald-700/80 flex-1">
            {t('questionAnswered')}
          </span>
          <motion.div animate={{ rotate: collapsed ? 0 : 90 }} transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1] }}>
            <ChevronRight className="w-4 h-4 text-muted-foreground/40 flex-shrink-0" />
          </motion.div>
        </motion.button>
      )}

      <AnimatePresence initial={false}>
        {!collapsed && (
          <motion.div
            key="content"
            {...collapseContentMotion}
            transition={collapseTransition}
            className="overflow-hidden"
          >
            {isAnswered ? (
              <div className="space-y-3 px-4 pb-3">
                {questions.map((q, qi) => {
                  const key = q.question
                  const answerValue = answers?.[key]
                  const wasOther = !!(isAnswered && answerValue && isOtherAnswer(q, answerValue))
                  const answeredLabels = isAnswered && answerValue
                    ? parseAnswerLabels(answerValue, q)
                    : []

                  return (
                    <div key={qi} className="space-y-2">
                      <div className="flex items-start gap-2">
                        <span className="inline-flex items-center px-2 py-0.5 rounded-md text-[11px] font-medium flex-shrink-0 bg-emerald-500/10 text-emerald-600/70">
                          {q.header}
                        </span>
                        <span className="text-sm text-foreground/80 leading-relaxed">
                          {q.question}
                        </span>
                      </div>
                      <AnsweredOptions
                        options={q.options}
                        selectedLabels={answeredLabels}
                        wasOther={wasOther}
                        otherValue={wasOther ? answerValue! : undefined}
                        multiSelect={!!q.multiSelect}
                        otherPrefix={t('questionOtherPrefix')}
                      />
                    </div>
                  )
                })}
              </div>
            ) : (
              <>
                <div className={cn('px-4 py-3 border-b', tone.borderSubtle)}>
                  {agentId && (
                    <div className="mb-1.5 inline-flex items-center px-2 py-0.5 rounded-md text-[11px] font-medium bg-muted/50 text-muted-foreground/70">
                      {t('questionFromSubAgent', { defaultValue: 'from sub-agent' })}
                    </div>
                  )}
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0 flex-1 text-[15px] font-semibold leading-relaxed text-foreground/90">
                      {currentQuestion.question}
                    </div>
                    {questions.length > 1 && (
                      <div className="shrink-0 pt-0.5 text-[14px] font-semibold text-muted-foreground/45">
                        {currentQuestionIndex + 1}/{questions.length}
                      </div>
                    )}
                  </div>
                </div>

                <div className="px-3 py-3">
                  {(() => {
                    const key = currentQuestion.question
                    return (
                      <div key={currentQuestionIndex}>
                        <PendingOptions
                          question={currentQuestion}
                          questionKey={key}
                          localAnswers={localAnswers}
                          otherInputs={otherInputs}
                          permissionProfile={permissionProfile}
                          onSelect={handleSelect}
                          onOtherInput={setOtherInputs}
                          otherLabel={t('questionOther')}
                          otherDesc={t('questionOtherDesc')}
                          previewPlaceholder={t('questionSelectPreview')}
                          inputPlaceholder={t('questionTypeAnswer')}
                        />
                      </div>
                    )
                  })()}
                </div>

                {!isAnswered && (
                  <div className={cn('flex items-center justify-between gap-3 px-4 py-2.5 border-t', tone.borderSubtle)}>
                    <span className="text-[11px] text-muted-foreground/40">
                      {isLastQuestion
                        ? (hasAnsweredAll ? t('questionReady', { defaultValue: 'Ready to submit' }) : t('questionChooseOption', { defaultValue: 'Choose an option to continue' }))
                        : (hasAnsweredCurrent ? t('questionNextHint', { defaultValue: 'Click next to continue' }) : t('questionChooseOption', { defaultValue: 'Choose an option to continue' }))}
                    </span>
                    <div className="flex items-center gap-2">
                      {currentQuestionIndex > 0 && (
                        <button
                          onClick={handlePrev}
                          className="h-7 px-3.5 text-[12px] font-semibold rounded-md transition-all duration-200 active:scale-[0.98] text-muted-foreground/70 hover:bg-muted/40"
                        >
                          {t('questionPrevious', { defaultValue: 'Previous' })}
                        </button>
                      )}
                      {isLastQuestion ? (
                        <button
                          onClick={handleSubmit}
                          disabled={!hasAnsweredAll}
                          className={cn(
                            'h-7 px-3.5 text-[12px] font-semibold rounded-md transition-all duration-200 active:scale-[0.98]',
                            hasAnsweredAll
                              ? cn('text-white shadow-sm hover:scale-[1.01]', tone.bgAction)
                              : 'bg-transparent text-muted-foreground/35 cursor-not-allowed'
                          )}
                        >
                          {t('questionSubmit')}
                        </button>
                      ) : (
                        <button
                          onClick={handleNext}
                          disabled={!hasAnsweredCurrent}
                          className={cn(
                            'h-7 px-3.5 text-[12px] font-semibold rounded-md transition-all duration-200 active:scale-[0.98]',
                            hasAnsweredCurrent
                              ? cn('text-white shadow-sm hover:scale-[1.01]', tone.bgAction)
                              : 'bg-transparent text-muted-foreground/35 cursor-not-allowed'
                          )}
                        >
                          {t('questionNext', { defaultValue: 'Next' })}
                        </button>
                      )}
                    </div>
                  </div>
                )}
              </>
            )}
          </motion.div>
        )}
      </AnimatePresence>
    </motion.div>
  )
}

function AnsweredOptions({
  options,
  selectedLabels,
  wasOther,
  otherValue,
  multiSelect,
  otherPrefix,
}: {
  options: QuestionOption[]
  selectedLabels: string[]
  wasOther: boolean
  otherValue: string | undefined
  multiSelect: boolean
  otherPrefix: string
}) {
  return (
    <div className="space-y-1">
      {options.map((o) => {
        const isSelected = selectedLabels.includes(o.label)
        return (
          <div
            key={o.label}
            className={cn(
              'px-3 py-2 rounded-lg border',
              isSelected
                ? 'border-emerald-500/30 bg-emerald-500/10'
                : 'border-transparent bg-transparent'
            )}
          >
            <div className="flex items-center gap-2">
              {multiSelect ? (
                <div className={cn(
                  'w-3.5 h-3.5 rounded border flex-shrink-0 flex items-center justify-center',
                  isSelected ? 'bg-emerald-500 border-emerald-500' : 'border-border/30'
                )}>
                  {isSelected && <Check className="w-2.5 h-2.5 text-white" />}
                </div>
              ) : (
                <div className={cn(
                  'w-3.5 h-3.5 rounded-full border flex-shrink-0 flex items-center justify-center',
                  isSelected ? 'border-emerald-500' : 'border-border/30'
                )}>
                  {isSelected && <div className="w-2 h-2 rounded-full bg-emerald-500" />}
                </div>
              )}
              <span className={cn(
                'text-[12px] font-medium',
                isSelected ? 'text-emerald-700/90' : 'text-foreground/30'
              )}>
                {o.label}
              </span>
              {o.description && !isSelected && (
                <span className="text-[11px] text-muted-foreground/30">{o.description}</span>
              )}
            </div>
          </div>
        )
      })}
      {wasOther && otherValue && (
        <div className="px-3 py-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10">
          <div className="flex items-center gap-2">
            {multiSelect ? (
              <div className="w-3.5 h-3.5 rounded bg-emerald-500 border-emerald-500 flex-shrink-0 flex items-center justify-center">
                <Check className="w-2.5 h-2.5 text-white" />
              </div>
            ) : (
              <div className="w-3.5 h-3.5 rounded-full border-emerald-500 border flex-shrink-0 flex items-center justify-center">
                <div className="w-2 h-2 rounded-full bg-emerald-500" />
              </div>
            )}
            <span className="text-[11px] text-emerald-600/60 font-medium">{otherPrefix}</span>
            <span className="text-[12px] font-medium text-emerald-700/90">{otherValue}</span>
          </div>
        </div>
      )}
    </div>
  )
}

function PendingOptions({
  question,
  questionKey,
  localAnswers,
  otherInputs,
  permissionProfile,
  onSelect,
  onOtherInput,
  otherLabel,
  otherDesc,
  previewPlaceholder,
  inputPlaceholder,
}: {
  question: Question
  questionKey: string
  localAnswers: Record<string, Record<string, boolean>>
  otherInputs: Record<string, string>
  permissionProfile?: string
  onSelect: (key: string, label: string, multi: boolean) => void
  onOtherInput: React.Dispatch<React.SetStateAction<Record<string, string>>>
  otherLabel: string
  otherDesc: string
  previewPlaceholder: string
  inputPlaceholder: string
}) {
  const q = question
  const key = questionKey
  const selected = localAnswers[key] || {}
  const multiSelect = !!q.multiSelect
  const hasPreview = q.options.some((o) => o.preview)
  const tone = getPermissionTone(permissionProfile)
  const otherSelected = !!selected[otherLabel]
  const otherInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!otherSelected) return

    const frame = window.requestAnimationFrame(() => {
      otherInputRef.current?.focus()
    })

    return () => window.cancelAnimationFrame(frame)
  }, [otherSelected, key])

  const renderSelectionMark = (active: boolean) => {
    if (multiSelect) {
      return (
        <div className={cn(
          'w-3.5 h-3.5 rounded border flex-shrink-0 flex items-center justify-center',
          active ? cn(tone.bgSolid, tone.borderStrong) : 'border-border/50'
        )}>
          {active && <Check className="w-2.5 h-2.5 text-white" />}
        </div>
      )
    }

    return (
      <div className={cn(
        'w-3.5 h-3.5 rounded-full border flex-shrink-0 flex items-center justify-center',
        active ? tone.borderStrong : 'border-border/50'
      )}>
        {active && <div className={cn('w-2 h-2 rounded-full', tone.bgSolid)} />}
      </div>
    )
  }

  const optionBtn = (o: QuestionOption, label: string) => (
    <button
      type="button"
      key={label}
      onClick={() => onSelect(key, label, multiSelect)}
      aria-pressed={!!selected[label]}
      className={cn(
        'w-full px-3 py-2.5 rounded-lg text-left transition-all duration-150 border',
        !!selected[label]
          ? cn('text-foreground/90 shadow-sm', tone.borderStrong, tone.bgSoft)
          : 'border-transparent hover:bg-muted/40 text-foreground/70'
      )}
    >
      <div className="flex items-center gap-2">
        {renderSelectionMark(!!selected[label])}
        <div className="min-w-0 flex flex-wrap items-baseline gap-x-1.5 gap-y-0.5">
          <span className={cn('text-[13px] font-medium', !!selected[label] && tone.text)}>{o.label}</span>
          {o.description && (
            <span className="text-[11px] text-muted-foreground/60">{o.description}</span>
          )}
        </div>
      </div>
    </button>
  )

  const focusOtherInput = () => {
    window.requestAnimationFrame(() => {
      otherInputRef.current?.focus()
    })
  }

  const handleOtherSelect = () => {
    const willBeSelected = multiSelect ? !otherSelected : true
    onSelect(key, otherLabel, multiSelect)
    if (willBeSelected) focusOtherInput()
  }

  const otherOption = (
    <div
      key={otherLabel}
      className={cn(
        'overflow-hidden rounded-lg border transition-all duration-150',
        otherSelected
          ? cn('bg-background/80 shadow-sm ring-1 ring-slate-500/10', tone.borderStrong)
          : 'border-transparent hover:bg-muted/40'
      )}
    >
      <button
        type="button"
        onClick={handleOtherSelect}
        aria-pressed={otherSelected}
        className="w-full px-3 py-2.5 text-left"
      >
        <div className="flex items-center gap-2">
          {renderSelectionMark(otherSelected)}
          <div className="min-w-0 flex flex-wrap items-baseline gap-x-1.5 gap-y-0.5">
            <span className={cn('text-[13px] font-medium', otherSelected ? tone.text : 'text-foreground/70')}>
              {otherLabel}
            </span>
            <span className="text-[11px] text-muted-foreground/60">
              {otherDesc}
            </span>
          </div>
        </div>
      </button>

      <AnimatePresence initial={false}>
        {otherSelected && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={collapseTransition}
            className="overflow-hidden"
          >
            <div className="px-3 pb-3 pl-[34px]">
              <input
                ref={otherInputRef}
                type="text"
                placeholder={inputPlaceholder}
                value={otherInputs[key] || ''}
                onChange={(e) => onOtherInput((prev) => ({ ...prev, [key]: e.target.value }))}
                aria-label={`${otherLabel}: ${otherDesc}`}
                className="h-8 w-full rounded-none border-0 border-b border-slate-500/20 bg-transparent px-0 text-[12px] text-foreground transition-colors placeholder:text-muted-foreground/40 focus:border-slate-500/45 focus:outline-none"
              />
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )

  return (
    <>
      {hasPreview ? (
        <div className="flex gap-3">
          <div className="flex-1 space-y-1">
            {q.options.map((o) => optionBtn(o, o.label))}
            {otherOption}
          </div>
          <div className="w-56 flex-shrink-0 rounded-lg border border-border/30 bg-muted/20 overflow-hidden">
            {(q.options.find((o) => selected[o.label])?.preview) ? (
              <div className="p-3 text-[12px] font-mono">
                <MarkdownRenderer content={q.options.find((o) => selected[o.label])!.preview!} />
              </div>
            ) : (
              <div className="p-3 text-[12px] text-muted-foreground/40 italic">
                {previewPlaceholder}
              </div>
            )}
          </div>
        </div>
      ) : (
        <div className="space-y-1.5">
          {q.options.map((o) => optionBtn(o, o.label))}
          {otherOption}
        </div>
      )}
    </>
  )
}
