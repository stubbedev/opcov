<?php

namespace App\Sheets;

final class UserTools
{
    use RecordFields;

    public function choices(): void
    {
        foreach (Choice::manualChoices() as $choice) {
            echo $choice->value;
        }
    }

    public function update(): void
    {
        foreach ($this->recordFieldParams() as $field) {
            echo $field;
        }
    }
}
