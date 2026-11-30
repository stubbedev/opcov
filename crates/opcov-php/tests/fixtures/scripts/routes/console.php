<?php

use App\Console\Reporter;
use Illuminate\Support\Facades\Schedule;

Schedule::call([new Reporter(), 'send'])->daily();
