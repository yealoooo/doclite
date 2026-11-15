import type { VariantProps } from 'class-variance-authority'
import { cva } from 'class-variance-authority'

export { default as Button } from './Button.vue'

// 按钮（M17，requirements 5.13）：一套样子——高 28px、圆角 7px、没有边框和阴影。
// - default：蓝色的主按钮（一页最多一个）；success、modify 是以前的语义色按钮，现在和主按钮同色。
// - outline、secondary：浅灰底的普通按钮；ghost：没有底色（悬停才有），图标按钮用它；link：蓝色文字。
// - destructive：浅灰底红字（工具栏、行内的删除、驳回）；确认框里的实心红按钮见 ConfirmDialog。
const PRIMARY = 'bg-primary text-primary-foreground hover:bg-primary/90'
const PLAIN = 'bg-secondary text-foreground hover:bg-fill-strong aria-expanded:bg-fill-strong'

export const buttonVariants = cva(
  'focus-visible:ring-ring/40 aria-invalid:ring-destructive/30 rounded-[7px] text-sm font-medium focus-visible:ring-3 aria-invalid:ring-3 active:not-aria-[haspopup]:opacity-80 [&_svg:not([class*=size-])]:size-4 group/button inline-flex shrink-0 items-center justify-center whitespace-nowrap transition-colors outline-none select-none disabled:pointer-events-none disabled:opacity-40 [&_svg]:pointer-events-none [&_svg]:shrink-0',
  {
    variants: {
      variant: {
        default: PRIMARY,
        outline: PLAIN,
        secondary: PLAIN,
        ghost: 'hover:bg-accent aria-expanded:bg-fill-strong',
        destructive: 'bg-secondary text-destructive hover:bg-fill-strong focus-visible:ring-destructive/30',
        link: 'text-primary hover:opacity-70',
        'success': PRIMARY,
        'modify': PRIMARY,
      },
      size: {
        'default': 'h-7 gap-1.5 px-3',
        'xs': 'h-6 gap-1 rounded-md px-2 text-xs [&_svg:not([class*=size-])]:size-3.5',
        'sm': 'h-7 gap-1 px-2.5',
        'lg': 'h-8 gap-1.5 px-4',
        'icon': 'size-7',
        'icon-xs': 'size-6 rounded-md [&_svg:not([class*=size-])]:size-3.5',
        'icon-sm': 'size-7',
        'icon-lg': 'size-8',
      },
    },
    compoundVariants: [
      // 图标按钮：图标是灰色的，悬停、按下（aria-pressed）时变深。
      {
        variant: 'ghost',
        size: ['icon', 'icon-xs', 'icon-sm', 'icon-lg'],
        class: 'text-muted-foreground hover:text-foreground aria-pressed:bg-fill-strong aria-pressed:text-foreground',
      },
    ],
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  },
)
export type ButtonVariants = VariantProps<typeof buttonVariants>
