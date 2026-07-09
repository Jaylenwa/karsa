import { Check } from 'lucide-react'
import { cn } from '@/utils/cn'
import type { Question } from '@/services/types'

interface AskUserDetailsProps {
  questions: Question[]
  answers?: Record<string, string>
}

function parseAnswerLabels(answer: string | undefined, multiSelect?: boolean): string[] {
  if (!answer) return []
  if (!multiSelect) return [answer]
  return answer.split(', ').map((part) => part.trim()).filter(Boolean)
}

function isSelectedAnswer(optionLabel: string, answerLabels: string[]) {
  return answerLabels.includes(optionLabel)
}

export function AskUserDetails({ questions, answers = {} }: AskUserDetailsProps) {
  if (questions.length === 0) {
    return null
  }

  return (
    <div className="space-y-5">
      {questions.map((question, index) => {
        const answer = answers[question.question]
        const answerLabels = parseAnswerLabels(answer, question.multiSelect)
        const knownSelected = question.options.some((option) => isSelectedAnswer(option.label, answerLabels))
        const customAnswer = answer && !knownSelected ? answer : ''

        return (
          <section key={`${question.question}-${index}`} className="space-y-3">
            <div className="flex items-start gap-3">
              {question.header && (
                <span className="mt-0.5 inline-flex shrink-0 items-center rounded-md bg-emerald-500/10 px-2 py-1 text-[12px] font-semibold text-emerald-700/80">
                  {question.header}
                </span>
              )}
              <div className="min-w-0 text-[15px] font-semibold leading-relaxed text-foreground/90">
                {question.question}
              </div>
            </div>

            <div className="space-y-2">
              {question.options.map((option) => {
                const selected = isSelectedAnswer(option.label, answerLabels)
                return (
                  <div
                    key={option.label}
                    className={cn(
                      'flex min-h-11 items-center gap-3 rounded-lg border px-3 py-2.5',
                      selected
                        ? 'border-emerald-500/35 bg-emerald-500/[0.08] text-emerald-800'
                        : 'border-transparent text-muted-foreground/40'
                    )}
                  >
                    <span
                      className={cn(
                        'flex h-4 w-4 shrink-0 items-center justify-center rounded-full border',
                        selected ? 'border-emerald-500 bg-emerald-500 text-white' : 'border-border/45'
                      )}
                    >
                      {selected && <Check className="h-3 w-3" />}
                    </span>
                    <div className="min-w-0">
                      <span className="text-[13px] font-semibold">{option.label}</span>
                      {option.description && (
                        <span className="ml-2 text-[12px] font-medium opacity-60">
                          {option.description}
                        </span>
                      )}
                    </div>
                  </div>
                )
              })}

              {customAnswer && (
                <div className="flex min-h-11 items-center gap-3 rounded-lg border border-emerald-500/35 bg-emerald-500/[0.08] px-3 py-2.5 text-emerald-800">
                  <span className="flex h-4 w-4 shrink-0 items-center justify-center rounded-full border border-emerald-500 bg-emerald-500 text-white">
                    <Check className="h-3 w-3" />
                  </span>
                  <span className="text-[13px] font-semibold">{customAnswer}</span>
                </div>
              )}
            </div>
          </section>
        )
      })}
    </div>
  )
}
