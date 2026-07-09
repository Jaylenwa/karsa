import larkLogo from '@/assets/channel-logos/lark.png'
import telegramLogo from '@/assets/channel-logos/telegram.svg'
import wechatLogo from '@/assets/channel-logos/wechat.png'
import { cn } from '@/utils/cn'

export type ChannelLogoId = 'feishu' | 'wechat' | 'telegram'

const logoById: Record<ChannelLogoId, string> = {
  feishu: larkLogo,
  wechat: wechatLogo,
  telegram: telegramLogo,
}

const logoClassById: Record<ChannelLogoId, string> = {
  feishu: 'scale-[1.02]',
  wechat: 'scale-[1.1]',
  telegram: 'scale-[1.08]',
}

interface ChannelLogoProps {
  id: ChannelLogoId
  className?: string
}

export function ChannelLogo({ id, className }: ChannelLogoProps) {
  return (
    <img
      src={logoById[id]}
      alt=""
      aria-hidden="true"
      className={cn('h-5 w-5 object-contain', logoClassById[id], className)}
      draggable={false}
    />
  )
}
