<?php

namespace App\Sheets;

final class WeeklyReport extends Report
{
    protected function sections(): array
    {
        return ['week', 'total'];
    }
}
