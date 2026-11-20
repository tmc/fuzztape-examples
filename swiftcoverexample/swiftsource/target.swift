// Only this file is instrumented. The target is synchronous and process-local.
private var phase: Int32 = 0
private var bugEnabled = false

@_cdecl("swiftcover_reset")
public func reset() {
    phase = 0
}

@_cdecl("swiftcover_set_bug")
public func setBug(_ enabled: Int32) {
    bugEnabled = enabled != 0
}

@_cdecl("swiftcover_step")
public func step(_ input: UInt8) {
    switch (phase, input) {
    case (_, 0): phase = 0
    case (0, 0x81): phase = 1
    case (1, 0xa6): phase = 2
    case (2, 0x50): phase = 3
    case (3, 0xc3):
        if bugEnabled {
            phase = 0
        } else {
            phase = 4
        }
    default: break
    }
}

@_cdecl("swiftcover_phase")
public func currentPhase() -> Int32 {
    return phase
}
