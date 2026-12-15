import React from 'react'

export interface InfraTabOption {
  id: string
  label: string
  meta?: string
  statusDot?: 'online' | 'offline'
  icon?: React.ReactNode
}

interface InfraTabsProps {
  tabs: InfraTabOption[]
  activeId: string
  onChange: (id: string) => void
  rightSlot?: React.ReactNode
}

export const InfraTabs: React.FC<InfraTabsProps> = ({
  tabs,
  activeId,
  onChange,
  rightSlot,
}) => {
  return (
    <div className="border-b border-[var(--border-subtle)] flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
      <div className="min-w-0 flex-1 overflow-x-auto no-scrollbar -mb-px">
        <div className="flex items-center gap-5 sm:gap-7 w-max min-w-full">
          {tabs.map((t) => {
            const active = t.id === activeId
            return (
              <button
                key={t.id}
                onClick={() => onChange(t.id)}
                className={`relative pb-3 pt-1 text-xs sm:text-[13px] inline-flex items-center gap-2 whitespace-nowrap transition-colors cursor-pointer ${
                  active
                    ? 'text-[var(--text-primary)] font-semibold'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-primary)] font-medium'
                }`}
              >
                {t.icon && (
                  <span className={active ? 'text-cyan-400' : 'text-[var(--text-muted)]'}>
                    {t.icon}
                  </span>
                )}
                {t.statusDot && (
                  <span
                    className={`h-2 w-2 rounded-full shrink-0 ${
                      t.statusDot === 'online' ? 'dot-live' : 'bg-rose-500'
                    }`}
                  />
                )}
                <span className={t.statusDot ? 'font-mono' : ''}>{t.label}</span>
                {t.meta && (
                  <span
                    className={`text-[11px] font-mono px-1.5 py-0.2 rounded-md ${
                      active
                        ? 'bg-cyan-500/12 text-cyan-400'
                        : 'text-[var(--text-muted)]'
                    }`}
                  >
                    {t.meta}
                  </span>
                )}

                {active && (
                  <span
                    className="absolute left-0 right-0 bottom-0 h-[2px] rounded-full"
                    style={{ background: 'linear-gradient(90deg, #e2e8f0, #38bdf8)' }}
                  />
                )}
              </button>
            )
          })}
        </div>
      </div>

      {rightSlot && <div className="pb-2.5 sm:pb-2 shrink-0">{rightSlot}</div>}
    </div>
  )
}
