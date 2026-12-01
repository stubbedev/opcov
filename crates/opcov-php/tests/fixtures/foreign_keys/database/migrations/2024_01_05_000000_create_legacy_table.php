<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('legacy', function (Blueprint $table) {
            $table->id();
            $table->foreignId('client_id')->constrained();
        });
        Schema::table('legacy', function (Blueprint $table) {
            $table->partitionByClient();
        });
    }
};
