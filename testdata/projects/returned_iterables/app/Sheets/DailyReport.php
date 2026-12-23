<?php

namespace App\Sheets;

final class DailyReport extends Report
{
    protected function sections(): array
    {
        return ['day'];
    }
}
