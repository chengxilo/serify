<?php
// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

/**
 * Stake mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped
 * container. An int reaches the model as a decimal string, as a 64-bit integer
 * does, and bits as the bool array a list<bool> is; the layout is at the top
 * of cases/stake.serify.
 */

declare(strict_types=1);

use Serify\Attributes\SerifyField;
use Serify\Attributes\SerifyModel;

#[SerifyModel]
class Stake
{
    private const FLAG_COUNT = 8;

    #[SerifyField] public string $validator = '0';
    #[SerifyField] public string $balance = '0';
    #[SerifyField] public string $delta = '0';
    #[SerifyField] public array $committee = [];
    #[SerifyField] public array $flags = [];

    public function marshal(): string
    {
        if (gmp_sign(gmp_init($this->balance, 10)) < 0) {
            throw new RuntimeException("balance {$this->balance} is not a uint256");
        }
        if (count($this->flags) !== self::FLAG_COUNT) {
            throw new RuntimeException('flags: want ' . self::FLAG_COUNT . ' bits, got ' . count($this->flags));
        }
        $committee = self::packBits($this->committee, true);
        return encodeInt($this->validator, 8)
             . encodeInt($this->balance, 32)
             . encodeInt($this->delta, 32)
             . pack('V', strlen($committee)) . $committee
             . self::packBits($this->flags, false);
    }

    public static function unmarshal(string $data): self
    {
        $s = new self();
        $off = 0;
        $s->validator = decodeUnsigned(readBytes($data, $off, 8));
        $s->balance = decodeUnsigned(readBytes($data, $off, 32));
        $s->delta = decodeSigned(readBytes($data, $off, 32));
        $s->committee = self::unpackBitlist(readLenPrefixed($data, $off));
        $s->flags = self::unpackBits(readBytes($data, $off, 1), self::FLAG_COUNT);
        if ($off !== strlen($data)) {
            throw new RuntimeException((strlen($data) - $off) . ' trailing bytes');
        }
        return $s;
    }

    /** Least-significant first; a Bitlist adds one more 1 bit after the last, which carries its length. */
    private static function packBits(array $bits, bool $delimited): string
    {
        $n = count($bits);
        $out = array_fill(0, $delimited ? intdiv($n, 8) + 1 : intdiv($n + 7, 8), 0);
        foreach ($bits as $i => $bit) {
            if ($bit) {
                $out[intdiv($i, 8)] |= 1 << ($i % 8);
            }
        }
        if ($delimited) {
            $out[intdiv($n, 8)] |= 1 << ($n % 8);
        }
        return $out === [] ? '' : pack('C*', ...$out);
    }

    private static function unpackBits(string $b, int $n): array
    {
        $out = [];
        for ($i = 0; $i < $n; $i++) {
            $out[] = (ord($b[intdiv($i, 8)]) & (1 << ($i % 8))) !== 0;
        }
        return $out;
    }

    /** A Bitlist's length is the position of its highest set bit, which must sit in the last byte. */
    private static function unpackBitlist(string $b): array
    {
        $last = $b === '' ? 0 : ord($b[strlen($b) - 1]);
        if ($last === 0) {
            throw new RuntimeException('committee: a Bitlist must end in a byte holding its delimiter bit');
        }
        $high = 7;
        while (($last & (1 << $high)) === 0) {
            $high--;
        }
        return self::unpackBits($b, 8 * (strlen($b) - 1) + $high);
    }
}
