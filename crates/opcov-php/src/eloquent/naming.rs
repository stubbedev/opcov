use super::implied::Use;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Slots {
    Every,
    First,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum On {
    Instance,
    Query,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Naming {
    Relations(Slots),
    Morph,
    BelongsTo,
    AttachedTo,
    Writes(On),
    Key(Use),
    Serializes,
    Instantiates,
}

const NAMINGS: [(&str, Naming); 87] = [
    ("with", Naming::Relations(Slots::Every)),
    ("load", Naming::Relations(Slots::Every)),
    ("loadMissing", Naming::Relations(Slots::Every)),
    ("withCount", Naming::Relations(Slots::Every)),
    ("loadCount", Naming::Relations(Slots::Every)),
    ("withOnly", Naming::Relations(Slots::First)),
    ("has", Naming::Relations(Slots::First)),
    ("orHas", Naming::Relations(Slots::First)),
    ("doesntHave", Naming::Relations(Slots::First)),
    ("orDoesntHave", Naming::Relations(Slots::First)),
    ("whereHas", Naming::Relations(Slots::First)),
    ("withWhereHas", Naming::Relations(Slots::First)),
    ("orWhereHas", Naming::Relations(Slots::First)),
    ("whereDoesntHave", Naming::Relations(Slots::First)),
    ("orWhereDoesntHave", Naming::Relations(Slots::First)),
    ("hasMorph", Naming::Relations(Slots::First)),
    ("orHasMorph", Naming::Relations(Slots::First)),
    ("doesntHaveMorph", Naming::Relations(Slots::First)),
    ("orDoesntHaveMorph", Naming::Relations(Slots::First)),
    ("whereHasMorph", Naming::Relations(Slots::First)),
    ("orWhereHasMorph", Naming::Relations(Slots::First)),
    ("whereDoesntHaveMorph", Naming::Relations(Slots::First)),
    ("orWhereDoesntHaveMorph", Naming::Relations(Slots::First)),
    ("whereRelation", Naming::Relations(Slots::First)),
    ("withWhereRelation", Naming::Relations(Slots::First)),
    ("orWhereRelation", Naming::Relations(Slots::First)),
    ("whereDoesntHaveRelation", Naming::Relations(Slots::First)),
    ("orWhereDoesntHaveRelation", Naming::Relations(Slots::First)),
    ("whereMorphRelation", Naming::Relations(Slots::First)),
    ("orWhereMorphRelation", Naming::Relations(Slots::First)),
    (
        "whereMorphDoesntHaveRelation",
        Naming::Relations(Slots::First),
    ),
    (
        "orWhereMorphDoesntHaveRelation",
        Naming::Relations(Slots::First),
    ),
    ("whereMorphedTo", Naming::Relations(Slots::First)),
    ("whereNotMorphedTo", Naming::Relations(Slots::First)),
    ("orWhereMorphedTo", Naming::Relations(Slots::First)),
    ("orWhereNotMorphedTo", Naming::Relations(Slots::First)),
    ("withAggregate", Naming::Relations(Slots::First)),
    ("withMax", Naming::Relations(Slots::First)),
    ("withMin", Naming::Relations(Slots::First)),
    ("withSum", Naming::Relations(Slots::First)),
    ("withAvg", Naming::Relations(Slots::First)),
    ("withExists", Naming::Relations(Slots::First)),
    ("loadAggregate", Naming::Relations(Slots::First)),
    ("loadMax", Naming::Relations(Slots::First)),
    ("loadMin", Naming::Relations(Slots::First)),
    ("loadSum", Naming::Relations(Slots::First)),
    ("loadAvg", Naming::Relations(Slots::First)),
    ("loadExists", Naming::Relations(Slots::First)),
    ("loadMorph", Naming::Morph),
    ("loadMorphAggregate", Naming::Morph),
    ("loadMorphCount", Naming::Morph),
    ("loadMorphMax", Naming::Morph),
    ("loadMorphMin", Naming::Morph),
    ("loadMorphSum", Naming::Morph),
    ("loadMorphAvg", Naming::Morph),
    ("whereBelongsTo", Naming::BelongsTo),
    ("orWhereBelongsTo", Naming::BelongsTo),
    ("whereAttachedTo", Naming::AttachedTo),
    ("orWhereAttachedTo", Naming::AttachedTo),
    ("fill", Naming::Writes(On::Instance)),
    ("forceFill", Naming::Writes(On::Instance)),
    ("update", Naming::Writes(On::Instance)),
    ("updateQuietly", Naming::Writes(On::Instance)),
    ("updateOrFail", Naming::Writes(On::Instance)),
    ("create", Naming::Writes(On::Query)),
    ("forceCreate", Naming::Writes(On::Query)),
    ("createQuietly", Naming::Writes(On::Query)),
    ("forceCreateQuietly", Naming::Writes(On::Query)),
    ("make", Naming::Writes(On::Query)),
    ("firstOrCreate", Naming::Writes(On::Query)),
    ("firstOrNew", Naming::Writes(On::Query)),
    ("updateOrCreate", Naming::Writes(On::Query)),
    ("createOrFirst", Naming::Writes(On::Query)),
    ("newModelInstance", Naming::Writes(On::Query)),
    ("createOne", Naming::Writes(On::Query)),
    ("makeOne", Naming::Writes(On::Query)),
    ("createOneQuietly", Naming::Writes(On::Query)),
    ("setAttribute", Naming::Key(Use::Set)),
    ("getAttribute", Naming::Key(Use::Get)),
    ("getAttributeValue", Naming::Key(Use::Get)),
    ("increment", Naming::Key(Use::GetSet)),
    ("decrement", Naming::Key(Use::GetSet)),
    ("incrementQuietly", Naming::Key(Use::GetSet)),
    ("decrementQuietly", Naming::Key(Use::GetSet)),
    ("toArray", Naming::Serializes),
    ("toJson", Naming::Serializes),
    ("jsonSerialize", Naming::Serializes),
];

pub(crate) const RELATION_DEFINITIONS: [&str; 10] = [
    "hasOne",
    "hasMany",
    "belongsTo",
    "belongsToMany",
    "morphOne",
    "morphMany",
    "morphToMany",
    "morphedByMany",
    "hasOneThrough",
    "hasManyThrough",
];

pub(crate) const FACTORY_RELATIONS: [&str; 2] = ["has", "for"];

pub(crate) fn naming(member: &str) -> Option<Naming> {
    if RELATION_DEFINITIONS
        .iter()
        .any(|name| return name.eq_ignore_ascii_case(member))
    {
        return Some(Naming::Instantiates);
    }
    return NAMINGS
        .iter()
        .find(|(name, _)| return name.eq_ignore_ascii_case(member))
        .map(|(_, naming)| return *naming);
}

pub(crate) fn factory_relation(member: &str) -> Option<&str> {
    return FACTORY_RELATIONS.iter().find_map(|prefix| {
        let head = member.get(..prefix.len())?;
        return head
            .eq_ignore_ascii_case(prefix)
            .then(|| return member.get(prefix.len()..))
            .flatten();
    });
}

pub(crate) fn reads_arguments(member: &str) -> bool {
    return naming(member).is_some() || factory_relation(member).is_some();
}
