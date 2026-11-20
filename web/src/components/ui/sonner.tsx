"use client"

import "sonner/dist/styles.css"
import { Toaster as Sonner, type ToasterProps } from "sonner"

import { CircleCheckIcon, InfoIcon, Loader2Icon, OctagonXIcon, TriangleAlertIcon } from "lucide-react"

const Toaster = ({ ...props }: ToasterProps) => {
  return (
    <Sonner
      className="group [&_[data-sonner-toast][data-styled=true]_[data-description]]:text-secondary-text!"
      icons={{
        success: (
          <CircleCheckIcon className="size-4"/>
        ),
        info: (
          <InfoIcon className="size-4"/>
        ),
        warning: (
          <TriangleAlertIcon className="size-4"/>
        ),
        error: (
          <OctagonXIcon className="size-4"/>
        ),
        loading: (
          <Loader2Icon className="size-4 animate-spin motion-reduce:animate-none"/>
        ),
      }}
      style={
        {
          "--normal-bg": "var(--popover)",
          "--normal-text": "var(--popover-foreground)",
          "--normal-border": "var(--border)",
          "--border-radius": "var(--radius)",
        } as React.CSSProperties
      }
      {...props}
    />
  )
}

export { Toaster }
