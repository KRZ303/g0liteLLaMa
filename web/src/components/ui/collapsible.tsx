import { Collapsible as CollapsiblePrimitive } from "@base-ui/react/collapsible"
import { cn } from "@/lib/utils"

const supportsFindInPage = typeof document !== "undefined" && "onbeforematch" in document.documentElement

function Collapsible({ ...props }: CollapsiblePrimitive.Root.Props) {
  return <CollapsiblePrimitive.Root data-slot="collapsible" {...props} />
}

function CollapsibleTrigger({ ...props }: CollapsiblePrimitive.Trigger.Props) {
  return (
    <CollapsiblePrimitive.Trigger data-slot="collapsible-trigger" {...props} />
  )
}

function CollapsibleContent({ className, hiddenUntilFound, ...props }: CollapsiblePrimitive.Panel.Props) {
  return (
    <CollapsiblePrimitive.Panel data-slot="collapsible-content" hiddenUntilFound={hiddenUntilFound && supportsFindInPage}
      className={(state) => cn("[&[hidden]]:[block-size:0] [&[hidden]]:overflow-clip", typeof className === "function" ? className(state) : className)}
      {...props} />
  )
}

export { Collapsible, CollapsibleTrigger, CollapsibleContent }
