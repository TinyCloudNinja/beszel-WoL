import { Trans, useLingui } from "@lingui/react/macro"
import { PowerIcon } from "lucide-react"
import { memo, useMemo, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { useToast } from "@/components/ui/use-toast"
import { isReadOnlyUser, pb } from "@/lib/api"
import { cn, formatShortDate } from "@/lib/utils"
import type { SystemRecord, WolSchedule } from "@/types"

const MAC_PATTERN = "[0-9A-Fa-f]{2}([:-][0-9A-Fa-f]{2}){5}"
const BROADCAST_PATTERN = "(\\d{1,3}\\.){3}\\d{1,3}"

/** Settings as last saved, used to tell whether the form has unsaved changes. */
type WolSettings = { mac: string; broadcast: string; schedule: WolSchedule | null }

function settingsFromSystem(system: SystemRecord): WolSettings {
	return {
		mac: system.wolMac ?? "",
		broadcast: system.wolBroadcast ?? "",
		schedule: system.wolSchedule ?? null,
	}
}

/** Button next to a system that opens its Wake-on-LAN settings. Hidden for read-only users. */
export const WolButton = memo(function WolButton({ system }: { system: SystemRecord }) {
	const [open, setOpen] = useState(false)
	const opened = useRef(false)
	const { t } = useLingui()

	if (isReadOnlyUser()) {
		return null
	}

	return (
		<>
			<Button
				variant="ghost"
				size="icon"
				aria-label={t`Wake-on-LAN`}
				title={t`Wake-on-LAN`}
				data-nolink
				onClick={() => {
					opened.current = true
					setOpen(true)
				}}
			>
				<PowerIcon className={cn("size-[1.1em] pointer-events-none", system.wolSchedule?.enabled && "text-primary")} />
			</Button>
			<Dialog open={open} onOpenChange={setOpen}>
				{opened.current && <WolDialogContent system={system} />}
			</Dialog>
		</>
	)
})

function WolDialogContent({ system }: { system: SystemRecord }) {
	const { t } = useLingui()
	const { toast } = useToast()
	const [saved, setSaved] = useState<WolSettings>(() => settingsFromSystem(system))
	const [mac, setMac] = useState(saved.mac)
	const [broadcast, setBroadcast] = useState(saved.broadcast)
	const [enabled, setEnabled] = useState(saved.schedule?.enabled ?? false)
	const [time, setTime] = useState(saved.schedule?.time ?? "07:00")
	const [days, setDays] = useState<number[]>(saved.schedule?.days ?? [1, 2, 3, 4, 5])
	const [loading, setLoading] = useState(false)

	const timeZone = saved.schedule?.tz || Intl.DateTimeFormat().resolvedOptions().timeZone
	const hasMac = mac.trim() !== ""
	const dayLabels = useMemo(() => {
		const fmt = new Intl.DateTimeFormat(undefined, { weekday: "short", timeZone: "UTC" })
		// 2024-01-07 is a Sunday, so index 0 is Sunday
		return [0, 1, 2, 3, 4, 5, 6].map((d) => fmt.format(new Date(Date.UTC(2024, 0, 7 + d))))
	}, [])

	const sortedDays = [...days].sort((a, b) => a - b)
	const dirty =
		mac.trim() !== saved.mac ||
		broadcast.trim() !== saved.broadcast ||
		(hasMac && enabled !== (saved.schedule?.enabled ?? false)) ||
		(hasMac &&
			enabled &&
			(time !== saved.schedule?.time || sortedDays.join() !== [...(saved.schedule?.days ?? [])].sort().join()))

	async function handleSave(e: React.FormEvent) {
		e.preventDefault()
		setLoading(true)
		const next: WolSettings = {
			mac: mac.trim(),
			broadcast: broadcast.trim(),
			// the schedule only makes sense with a MAC address, so clearing the MAC clears the schedule
			schedule: hasMac ? { enabled, time, days: sortedDays, tz: timeZone } : null,
		}
		try {
			await pb.collection("systems").update(system.id, {
				wolMac: next.mac,
				wolBroadcast: next.broadcast,
				wolSchedule: next.schedule,
			})
			setSaved(next)
			toast({ title: t`Wake-on-LAN settings saved` })
		} catch (err: unknown) {
			toast({ variant: "destructive", title: t`Error`, description: (err as Error)?.message })
		} finally {
			setLoading(false)
		}
	}

	async function sendWake() {
		setLoading(true)
		try {
			const { mac: sentMac } = await pb.send<{ mac: string }>("/api/beszel/wol", {
				method: "POST",
				body: { system: system.id },
			})
			toast({ title: t`Wake signal sent`, description: t`Magic packet sent to ${sentMac}` })
		} catch (err: unknown) {
			toast({ variant: "destructive", title: t`Error`, description: (err as Error)?.message })
		} finally {
			setLoading(false)
		}
	}

	return (
		<DialogContent className="max-w-md">
			<DialogHeader>
				<DialogTitle className="truncate pe-8">
					<Trans>Wake-on-LAN: {system.name}</Trans>
				</DialogTitle>
				<DialogDescription>
					<Trans>
						Send a magic packet to wake this system. The hub must be on the same network segment as the system.
					</Trans>
				</DialogDescription>
			</DialogHeader>
			<form onSubmit={handleSave} className="grid gap-4">
				<div className="grid xs:grid-cols-[auto_1fr] gap-y-3 gap-x-4 items-center">
					<Label htmlFor="wol-mac" className="xs:text-end">
						<Trans>MAC address</Trans>
					</Label>
					<Input
						id="wol-mac"
						placeholder="AA:BB:CC:DD:EE:FF"
						value={mac}
						pattern={MAC_PATTERN}
						title={t`Six hex pairs, e.g. AA:BB:CC:DD:EE:FF`}
						onChange={(e) => setMac(e.target.value)}
					/>
					<Label htmlFor="wol-broadcast" className="xs:text-end">
						<Trans>Broadcast</Trans>
					</Label>
					<Input
						id="wol-broadcast"
						placeholder="255.255.255.255"
						value={broadcast}
						pattern={BROADCAST_PATTERN}
						title={t`IPv4 address, e.g. 192.168.1.255. Leave empty for 255.255.255.255`}
						onChange={(e) => setBroadcast(e.target.value)}
					/>
				</div>

				<div className="grid gap-3 rounded-lg border p-4">
					<div className="flex items-center justify-between gap-4">
						<Label htmlFor="wol-schedule-enabled" className={cn(!hasMac && "text-muted-foreground")}>
							<Trans>Wake on schedule</Trans>
						</Label>
						<Switch
							id="wol-schedule-enabled"
							checked={enabled && hasMac}
							disabled={!hasMac}
							onCheckedChange={setEnabled}
						/>
					</div>
					<div className="grid xs:grid-cols-[auto_1fr] gap-y-3 gap-x-4 items-center">
						<Label htmlFor="wol-time" className="xs:text-end">
							<Trans>Time</Trans>
						</Label>
						<Input
							id="wol-time"
							type="time"
							required
							value={time}
							disabled={!enabled || !hasMac}
							className="w-32"
							onChange={(e) => setTime(e.target.value)}
						/>
					</div>
					<div className="flex gap-1">
						{[0, 1, 2, 3, 4, 5, 6].map((d) => {
							const active = days.includes(d)
							return (
								<Button
									key={d}
									type="button"
									size="sm"
									variant={active ? "default" : "outline"}
									aria-pressed={active}
									disabled={!enabled || !hasMac}
									className="flex-1 px-0"
									onClick={() => setDays(active ? days.filter((x) => x !== d) : [...days, d])}
								>
									{dayLabels[d]}
								</Button>
							)
						})}
					</div>
					<p className="text-xs text-muted-foreground">
						<Trans>Time zone: {timeZone}</Trans>
					</p>
				</div>

				{saved.mac && system.wolLastRun && (
					<p className="text-sm text-muted-foreground">
						<Trans>Last wake signal: {formatShortDate(system.wolLastRun)}</Trans>
					</p>
				)}

				<DialogFooter className="flex flex-col gap-2 sm:flex-row sm:justify-between">
					<Button
						type="button"
						variant="outline"
						disabled={loading || dirty || !saved.mac}
						title={dirty ? t`Save changes before sending` : undefined}
						onClick={sendWake}
					>
						<Trans>Send wake signal</Trans>
					</Button>
					<Button type="submit" disabled={loading || !dirty}>
						<Trans>Save</Trans>
					</Button>
				</DialogFooter>
			</form>
		</DialogContent>
	)
}
