<?php

namespace App\Loops;

trait RecordFields
{
    protected const array USER_FIELD_KINDS = ['name' => 'string', 'email' => 'string', 'phone' => 'string'];

    /** @return list<string> */
    protected function recordFieldParams(): array
    {
        return array_keys(self::USER_FIELD_KINDS);
    }

    protected function recordFieldNames(): array
    {
        return array_keys(self::USER_FIELD_KINDS);
    }
}
