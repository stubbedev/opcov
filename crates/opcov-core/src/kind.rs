use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
pub enum EdgeKind {
    Flow,
    IfTrue,
    IfFalse,
    ShortCircuit,
    Evaluate,
    CoalesceValue,
    CoalesceFallback,
    TernaryValue,
    TernaryFallback,
    NullsafeNull,
    NullsafeValue,
    MatchArm(u32),
    MatchNoArm,
    SwitchCase(u32),
    SwitchDefault,
    LoopEnter,
    LoopSkip,
    LoopBack,
    LoopExit,
    Catch,
    Finally,
    FinallyException,
    Engine,
    Jump,
}

impl EdgeKind {
    #[must_use]
    pub const fn is_outcome(self) -> bool {
        return !matches!(self, Self::Flow);
    }

    #[must_use]
    pub const fn counts_toward_verdict(self) -> bool {
        return !matches!(
            self,
            Self::Flow | Self::Engine | Self::LoopEnter | Self::LoopSkip
        );
    }

    #[must_use]
    pub const fn is_loop(self) -> bool {
        return matches!(
            self,
            Self::LoopEnter | Self::LoopSkip | Self::LoopBack | Self::LoopExit
        );
    }

    #[must_use]
    pub fn named(name: &str) -> Option<Self> {
        let numbered = |prefix: &str| {
            return name
                .strip_prefix(prefix)
                .and_then(|rest| return rest.strip_prefix('('))
                .and_then(|rest| return rest.strip_suffix(')'))
                .filter(|digits| return digits.bytes().all(|byte| return byte.is_ascii_digit()))
                .and_then(|digits| return digits.parse::<u32>().ok());
        };
        if let Some(arm) = numbered("MatchArm") {
            return Some(Self::MatchArm(arm));
        }
        if let Some(case) = numbered("SwitchCase") {
            return Some(Self::SwitchCase(case));
        }
        return match name {
            "Flow" => Some(Self::Flow),
            "IfTrue" => Some(Self::IfTrue),
            "IfFalse" => Some(Self::IfFalse),
            "ShortCircuit" => Some(Self::ShortCircuit),
            "Evaluate" => Some(Self::Evaluate),
            "CoalesceValue" => Some(Self::CoalesceValue),
            "CoalesceFallback" => Some(Self::CoalesceFallback),
            "TernaryValue" => Some(Self::TernaryValue),
            "TernaryFallback" => Some(Self::TernaryFallback),
            "NullsafeNull" => Some(Self::NullsafeNull),
            "NullsafeValue" => Some(Self::NullsafeValue),
            "MatchNoArm" => Some(Self::MatchNoArm),
            "SwitchDefault" => Some(Self::SwitchDefault),
            "LoopEnter" => Some(Self::LoopEnter),
            "LoopSkip" => Some(Self::LoopSkip),
            "LoopBack" => Some(Self::LoopBack),
            "LoopExit" => Some(Self::LoopExit),
            "Catch" => Some(Self::Catch),
            "Finally" => Some(Self::Finally),
            "FinallyException" => Some(Self::FinallyException),
            "Engine" => Some(Self::Engine),
            "Jump" => Some(Self::Jump),
            _ => None,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
pub enum LoopKind {
    Foreach,
    For,
    While,
    DoWhile,
}

#[cfg(test)]
mod tests {
    use super::EdgeKind;

    #[test]
    fn every_kind_is_named_by_its_debug_spelling() {
        let kinds = [
            EdgeKind::Flow,
            EdgeKind::IfTrue,
            EdgeKind::IfFalse,
            EdgeKind::ShortCircuit,
            EdgeKind::Evaluate,
            EdgeKind::CoalesceValue,
            EdgeKind::CoalesceFallback,
            EdgeKind::TernaryValue,
            EdgeKind::TernaryFallback,
            EdgeKind::NullsafeNull,
            EdgeKind::NullsafeValue,
            EdgeKind::MatchArm(0),
            EdgeKind::MatchArm(12),
            EdgeKind::MatchNoArm,
            EdgeKind::SwitchCase(3),
            EdgeKind::SwitchDefault,
            EdgeKind::LoopEnter,
            EdgeKind::LoopSkip,
            EdgeKind::LoopBack,
            EdgeKind::LoopExit,
            EdgeKind::Catch,
            EdgeKind::Finally,
            EdgeKind::FinallyException,
            EdgeKind::Engine,
            EdgeKind::Jump,
        ];
        for kind in kinds {
            assert_eq!(EdgeKind::named(&format!("{kind:?}")), Some(kind));
        }
        for unknown in [
            "iftrue",
            "MatchArm",
            "MatchArm()",
            "MatchArm(+1)",
            "MatchArm(1",
            "Arm(1)",
        ] {
            assert_eq!(EdgeKind::named(unknown), None, "{unknown}");
        }
    }
}
