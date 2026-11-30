const PRIME32_1: u64 = 0x9E37_79B1;
const PRIME32_2: u64 = 0x85EB_CA77;
const PRIME32_3: u64 = 0xC2B2_AE3D;
const PRIME64_1: u64 = 0x9E37_79B1_85EB_CA87;
const PRIME64_2: u64 = 0xC2B2_AE3D_27D4_EB4F;
const PRIME64_3: u64 = 0x1656_67B1_9E37_79F9;
const PRIME64_4: u64 = 0x85EB_CA77_C2B2_AE63;
const PRIME64_5: u64 = 0x27D4_EB2F_1656_67C5;
const PRIME_MX1: u64 = 0x1656_6791_9E37_79F9;
const PRIME_MX2: u64 = 0x9FB2_1C65_1E98_DF25;
const STRIPE: usize = 64;
const CONSUME_RATE: usize = 8;
const MIDSIZE_START: usize = 3;
const MIDSIZE_LAST: usize = 17;
const SECRET_MIN: usize = 136;
const LAST_ACCUMULATOR_START: usize = 7;
const MERGE_START: usize = 11;

const SECRET: [u8; 192] = [
    0xb8, 0xfe, 0x6c, 0x39, 0x23, 0xa4, 0x4b, 0xbe, 0x7c, 0x01, 0x81, 0x2c, 0xf7, 0x21, 0xad, 0x1c,
    0xde, 0xd4, 0x6d, 0xe9, 0x83, 0x90, 0x97, 0xdb, 0x72, 0x40, 0xa4, 0xa4, 0xb7, 0xb3, 0x67, 0x1f,
    0xcb, 0x79, 0xe6, 0x4e, 0xcc, 0xc0, 0xe5, 0x78, 0x82, 0x5a, 0xd0, 0x7d, 0xcc, 0xff, 0x72, 0x21,
    0xb8, 0x08, 0x46, 0x74, 0xf7, 0x43, 0x24, 0x8e, 0xe0, 0x35, 0x90, 0xe6, 0x81, 0x3a, 0x26, 0x4c,
    0x3c, 0x28, 0x52, 0xbb, 0x91, 0xc3, 0x00, 0xcb, 0x88, 0xd0, 0x65, 0x8b, 0x1b, 0x53, 0x2e, 0xa3,
    0x71, 0x64, 0x48, 0x97, 0xa2, 0x0d, 0xf9, 0x4e, 0x38, 0x19, 0xef, 0x46, 0xa9, 0xde, 0xac, 0xd8,
    0xa8, 0xfa, 0x76, 0x3f, 0xe3, 0x9c, 0x34, 0x3f, 0xf9, 0xdc, 0xbb, 0xc7, 0xc7, 0x0b, 0x4f, 0x1d,
    0x8a, 0x51, 0xe0, 0x4b, 0xcd, 0xb4, 0x59, 0x31, 0xc8, 0x9f, 0x7e, 0xc9, 0xd9, 0x78, 0x73, 0x64,
    0xea, 0xc5, 0xac, 0x83, 0x34, 0xd3, 0xeb, 0xc3, 0xc5, 0x81, 0xa0, 0xff, 0xfa, 0x13, 0x63, 0xeb,
    0x17, 0x0d, 0xdd, 0x51, 0xb7, 0xf0, 0xda, 0x49, 0xd3, 0x16, 0x55, 0x26, 0x29, 0xd4, 0x68, 0x9e,
    0x2b, 0x16, 0xbe, 0x58, 0x7d, 0x47, 0xa1, 0xfc, 0x8f, 0xf8, 0xb8, 0xd1, 0x7a, 0xd0, 0x31, 0xce,
    0x45, 0xcb, 0x3a, 0x8f, 0x95, 0x16, 0x04, 0x28, 0xaf, 0xd7, 0xfb, 0xca, 0xbb, 0x4b, 0x40, 0x7e,
];

fn read64(bytes: &[u8], at: usize) -> u64 {
    let mut word = [0_u8; 8];
    for (slot, byte) in word.iter_mut().zip(bytes.iter().skip(at)) {
        *slot = *byte;
    }
    return u64::from_le_bytes(word);
}

fn read32(bytes: &[u8], at: usize) -> u64 {
    let mut word = [0_u8; 4];
    for (slot, byte) in word.iter_mut().zip(bytes.iter().skip(at)) {
        *slot = *byte;
    }
    return u64::from(u32::from_le_bytes(word));
}

fn byte(bytes: &[u8], at: usize) -> u64 {
    return u64::from(bytes.get(at).copied().unwrap_or_default());
}

fn wide(left: u64, right: u64) -> (u64, u64) {
    let product = u128::from(left).wrapping_mul(u128::from(right));
    let low = u64::try_from(product & u128::from(u64::MAX)).unwrap_or_default();
    let high = u64::try_from(product >> 64_u32).unwrap_or_default();
    return (low, high);
}

fn fold(left: u64, right: u64) -> u64 {
    let (low, high) = wide(left, right);
    return low ^ high;
}

const fn low32(value: u64) -> u64 {
    return value & 0xFFFF_FFFF;
}

const fn avalanche64(mut hash: u64) -> u64 {
    hash ^= hash >> 33_u32;
    hash = hash.wrapping_mul(PRIME64_2);
    hash ^= hash >> 29_u32;
    hash = hash.wrapping_mul(PRIME64_3);
    hash ^= hash >> 32_u32;
    return hash;
}

const fn avalanche3(mut hash: u64) -> u64 {
    hash ^= hash >> 37_u32;
    hash = hash.wrapping_mul(PRIME_MX1);
    hash ^= hash >> 32_u32;
    return hash;
}

fn length(input: &[u8]) -> u64 {
    return u64::try_from(input.len()).unwrap_or(u64::MAX);
}

fn tiny(input: &[u8]) -> (u64, u64) {
    let len = input.len();
    let first = byte(input, 0);
    let middle = byte(input, len >> 1_u32);
    let last = byte(input, len.saturating_sub(1));
    let combined_low = (first << 16_u32) | (middle << 24_u32) | last | (length(input) << 8_u32);
    let low_word = u32::try_from(combined_low).unwrap_or_default();
    let combined_high = u64::from(low_word.swap_bytes().rotate_left(13));
    let flip_low = low32(read32(&SECRET, 0) ^ read32(&SECRET, 4));
    let flip_high = low32(read32(&SECRET, 8) ^ read32(&SECRET, 12));
    return (
        avalanche64(combined_low ^ flip_low),
        avalanche64(combined_high ^ flip_high),
    );
}

fn small(input: &[u8]) -> (u64, u64) {
    let len = input.len();
    let input_low = read32(input, 0);
    let input_high = read32(input, len.saturating_sub(4));
    let joined = input_low.wrapping_add(input_high << 32_u32);
    let flip = read64(&SECRET, 16) ^ read64(&SECRET, 24);
    let keyed = joined ^ flip;
    let (mut low, mut high) = wide(keyed, PRIME64_1.wrapping_add(length(input) << 2_u32));
    high = high.wrapping_add(low << 1_u32);
    low ^= high >> 3_u32;
    low ^= low >> 35_u32;
    low = low.wrapping_mul(PRIME_MX2);
    low ^= low >> 28_u32;
    high = avalanche3(high);
    return (low, high);
}

fn medium(input: &[u8]) -> (u64, u64) {
    let len = input.len();
    let flip_low = read64(&SECRET, 32) ^ read64(&SECRET, 40);
    let flip_high = read64(&SECRET, 48) ^ read64(&SECRET, 56);
    let input_low = read64(input, 0);
    let mut input_high = read64(input, len.saturating_sub(8));
    let (mut low, mut high) = wide(input_low ^ input_high ^ flip_low, PRIME64_1);
    low = low.wrapping_add(length(input).wrapping_sub(1) << 54_u32);
    input_high ^= flip_high;
    high = high
        .wrapping_add(input_high)
        .wrapping_add(low32(input_high).wrapping_mul(PRIME32_2.wrapping_sub(1)));
    low ^= high.swap_bytes();
    let (final_low, final_high) = wide(low, PRIME64_2);
    let final_high = final_high.wrapping_add(high.wrapping_mul(PRIME64_2));
    return (avalanche3(final_low), avalanche3(final_high));
}

fn mix16(input: &[u8], at: usize, secret: usize, seed: u64) -> u64 {
    let input_low = read64(input, at);
    let input_high = read64(input, at.saturating_add(8));
    return fold(
        input_low ^ read64(&SECRET, secret).wrapping_add(seed),
        input_high ^ read64(&SECRET, secret.saturating_add(8)).wrapping_sub(seed),
    );
}

fn mix32(
    accumulator: (u64, u64),
    input: &[u8],
    first: usize,
    second: usize,
    secret: usize,
    seed: u64,
) -> (u64, u64) {
    let (mut low, mut high) = accumulator;
    low = low.wrapping_add(mix16(input, first, secret, seed));
    low ^= read64(input, second).wrapping_add(read64(input, second.saturating_add(8)));
    high = high.wrapping_add(mix16(input, second, secret.saturating_add(16), seed));
    high ^= read64(input, first).wrapping_add(read64(input, first.saturating_add(8)));
    return (low, high);
}

const fn finish(accumulator: (u64, u64), len: u64) -> (u64, u64) {
    let (low, high) = accumulator;
    let summed = low.wrapping_add(high);
    let mixed = low
        .wrapping_mul(PRIME64_1)
        .wrapping_add(high.wrapping_mul(PRIME64_4))
        .wrapping_add(len.wrapping_mul(PRIME64_2));
    return (avalanche3(summed), 0_u64.wrapping_sub(avalanche3(mixed)));
}

fn large(input: &[u8]) -> (u64, u64) {
    let len = input.len();
    let mut accumulator = (length(input).wrapping_mul(PRIME64_1), 0);
    let tail = |offset: usize| return len.saturating_sub(offset);
    if len > 32 {
        if len > 64 {
            if len > 96 {
                accumulator = mix32(accumulator, input, 48, tail(64), 96, 0);
            }
            accumulator = mix32(accumulator, input, 32, tail(48), 64, 0);
        }
        accumulator = mix32(accumulator, input, 16, tail(32), 32, 0);
    }
    accumulator = mix32(accumulator, input, 0, tail(16), 0, 0);
    return finish(accumulator, length(input));
}

fn larger(input: &[u8]) -> (u64, u64) {
    let len = input.len();
    let rounds = len / 32;
    let mut accumulator = (length(input).wrapping_mul(PRIME64_1), 0);
    for round in 0..4_usize {
        let at = round.saturating_mul(32);
        accumulator = mix32(accumulator, input, at, at.saturating_add(16), at, 0);
    }
    accumulator = (avalanche3(accumulator.0), avalanche3(accumulator.1));
    for round in 4..rounds {
        let at = round.saturating_mul(32);
        let secret = MIDSIZE_START.saturating_add(round.saturating_sub(4).saturating_mul(32));
        accumulator = mix32(accumulator, input, at, at.saturating_add(16), secret, 0);
    }
    let secret = SECRET_MIN.saturating_sub(MIDSIZE_LAST).saturating_sub(16);
    accumulator = mix32(
        accumulator,
        input,
        len.saturating_sub(16),
        len.saturating_sub(32),
        secret,
        0,
    );
    return finish(accumulator, length(input));
}

fn stripe(accumulators: &mut [u64; 8], input: &[u8], at: usize, secret: usize) {
    for lane in 0..8_usize {
        let offset = lane.saturating_mul(8);
        let data = read64(input, at.saturating_add(offset));
        let key = data ^ read64(&SECRET, secret.saturating_add(offset));
        if let Some(slot) = accumulators.get_mut(lane ^ 1) {
            *slot = slot.wrapping_add(data);
        }
        if let Some(slot) = accumulators.get_mut(lane) {
            *slot = slot.wrapping_add(low32(key).wrapping_mul(key >> 32_u32));
        }
    }
}

fn stripes(accumulators: &mut [u64; 8], input: &[u8], at: usize, count: usize) {
    for index in 0..count {
        stripe(
            accumulators,
            input,
            at.saturating_add(index.saturating_mul(STRIPE)),
            index.saturating_mul(CONSUME_RATE),
        );
    }
}

fn scramble(accumulators: &mut [u64; 8]) {
    let secret = SECRET.len().saturating_sub(STRIPE);
    for (lane, slot) in accumulators.iter_mut().enumerate() {
        let key = read64(&SECRET, secret.saturating_add(lane.saturating_mul(8)));
        let mut value = *slot;
        value ^= value >> 47_u32;
        value ^= key;
        *slot = value.wrapping_mul(PRIME32_1);
    }
}

fn merge(accumulators: &[u64; 8], secret: usize, start: u64) -> u64 {
    let mut result = start;
    for pair in 0..4_usize {
        let lane = pair.saturating_mul(2);
        let first = accumulators.get(lane).copied().unwrap_or_default();
        let second = accumulators
            .get(lane.saturating_add(1))
            .copied()
            .unwrap_or_default();
        let offset = secret.saturating_add(pair.saturating_mul(16));
        result = result.wrapping_add(fold(
            first ^ read64(&SECRET, offset),
            second ^ read64(&SECRET, offset.saturating_add(8)),
        ));
    }
    return avalanche3(result);
}

fn long(input: &[u8]) -> (u64, u64) {
    let len = input.len();
    let mut accumulators = [
        PRIME32_3, PRIME64_1, PRIME64_2, PRIME64_3, PRIME64_4, PRIME32_2, PRIME64_5, PRIME32_1,
    ];
    let per_block = SECRET.len().saturating_sub(STRIPE) / CONSUME_RATE;
    let block = STRIPE.saturating_mul(per_block);
    let blocks = len.saturating_sub(1).checked_div(block).unwrap_or_default();
    for index in 0..blocks {
        stripes(
            &mut accumulators,
            input,
            index.saturating_mul(block),
            per_block,
        );
        scramble(&mut accumulators);
    }
    let consumed = block.saturating_mul(blocks);
    let remaining = len.saturating_sub(1).saturating_sub(consumed) / STRIPE;
    stripes(&mut accumulators, input, consumed, remaining);
    stripe(
        &mut accumulators,
        input,
        len.saturating_sub(STRIPE),
        SECRET
            .len()
            .saturating_sub(STRIPE)
            .saturating_sub(LAST_ACCUMULATOR_START),
    );
    let low = merge(
        &accumulators,
        MERGE_START,
        length(input).wrapping_mul(PRIME64_1),
    );
    let high = merge(
        &accumulators,
        SECRET
            .len()
            .saturating_sub(STRIPE)
            .saturating_sub(MERGE_START),
        !length(input).wrapping_mul(PRIME64_2),
    );
    return (low, high);
}

pub(crate) fn xxh128(input: &[u8]) -> String {
    let (low, high) = match input.len() {
        0 => (
            avalanche64(read64(&SECRET, 64) ^ read64(&SECRET, 72)),
            avalanche64(read64(&SECRET, 80) ^ read64(&SECRET, 88)),
        ),
        1..=3 => tiny(input),
        4..=8 => small(input),
        9..=16 => medium(input),
        17..=128 => large(input),
        129..=240 => larger(input),
        _ => long(input),
    };
    return format!("{high:016x}{low:016x}");
}

pub(crate) fn crc32(input: &[u8]) -> u32 {
    let mut value = u32::MAX;
    for byte in input {
        value ^= u32::from(*byte);
        for _ in 0..8 {
            value = if value & 1 == 1 {
                (value >> 1_u32) ^ 0xEDB8_8320
            } else {
                value >> 1_u32
            };
        }
    }
    return !value;
}

const SHIFTS: [u32; 64] = [
    7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9,
    14, 20, 5, 9, 14, 20, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 6, 10, 15,
    21, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21,
];

const SINES: [u32; 64] = [
    0xd76a_a478,
    0xe8c7_b756,
    0x2420_70db,
    0xc1bd_ceee,
    0xf57c_0faf,
    0x4787_c62a,
    0xa830_4613,
    0xfd46_9501,
    0x6980_98d8,
    0x8b44_f7af,
    0xffff_5bb1,
    0x895c_d7be,
    0x6b90_1122,
    0xfd98_7193,
    0xa679_438e,
    0x49b4_0821,
    0xf61e_2562,
    0xc040_b340,
    0x265e_5a51,
    0xe9b6_c7aa,
    0xd62f_105d,
    0x0244_1453,
    0xd8a1_e681,
    0xe7d3_fbc8,
    0x21e1_cde6,
    0xc337_07d6,
    0xf4d5_0d87,
    0x455a_14ed,
    0xa9e3_e905,
    0xfcef_a3f8,
    0x676f_02d9,
    0x8d2a_4c8a,
    0xfffa_3942,
    0x8771_f681,
    0x6d9d_6122,
    0xfde5_380c,
    0xa4be_ea44,
    0x4bde_cfa9,
    0xf6bb_4b60,
    0xbebf_bc70,
    0x289b_7ec6,
    0xeaa1_27fa,
    0xd4ef_3085,
    0x0488_1d05,
    0xd9d4_d039,
    0xe6db_99e5,
    0x1fa2_7cf8,
    0xc4ac_5665,
    0xf429_2244,
    0x432a_ff97,
    0xab94_23a7,
    0xfc93_a039,
    0x655b_59c3,
    0x8f0c_cc92,
    0xffef_f47d,
    0x8584_5dd1,
    0x6fa8_7e4f,
    0xfe2c_e6e0,
    0xa301_4314,
    0x4e08_11a1,
    0xf753_7e82,
    0xbd3a_f235,
    0x2ad7_d2bb,
    0xeb86_d391,
];

pub(crate) fn md5(input: &[u8]) -> String {
    let mut message = input.to_vec();
    let bits = length(input).wrapping_mul(8);
    message.push(0x80);
    while message.len() % 64 != 56 {
        message.push(0);
    }
    message.extend_from_slice(&bits.to_le_bytes());
    let mut state: [u32; 4] = [0x6745_2301, 0xefcd_ab89, 0x98ba_dcfe, 0x1032_5476];
    for chunk in message.as_chunks::<64>().0 {
        let words: Vec<u32> = chunk
            .as_chunks::<4>()
            .0
            .iter()
            .map(|word| return u32::from_le_bytes(*word))
            .collect();
        let [mut a, mut b, mut c, mut d] = state;
        for (round, (shift, sine)) in SHIFTS.iter().zip(SINES.iter()).enumerate() {
            let (mixed, index) = match round / 16 {
                0 => ((b & c) | (!b & d), round),
                1 => (
                    (d & b) | (!d & c),
                    round.wrapping_mul(5).wrapping_add(1) % 16,
                ),
                2 => (b ^ c ^ d, round.wrapping_mul(3).wrapping_add(5) % 16),
                _ => (c ^ (b | !d), round.wrapping_mul(7) % 16),
            };
            let word = words.get(index).copied().unwrap_or_default();
            let rotated = a
                .wrapping_add(mixed)
                .wrapping_add(*sine)
                .wrapping_add(word)
                .rotate_left(*shift);
            a = d;
            d = c;
            c = b;
            b = b.wrapping_add(rotated);
        }
        for (slot, value) in state.iter_mut().zip([a, b, c, d]) {
            *slot = slot.wrapping_add(value);
        }
    }
    return state
        .iter()
        .flat_map(|word| return word.to_le_bytes())
        .map(|octet| return format!("{octet:02x}"))
        .collect();
}
